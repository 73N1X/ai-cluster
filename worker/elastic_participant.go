package main

import (
	"ai-cluster/protocol"
	"context"
	"fmt"
	"strings"
	"time"
)

// Revalidate physical identity, capacity and live memory before any launch.
// The CUDA process launcher independently checks the masked CUDA inventory.
func validateElasticParticipantInventory(distribution *protocol.RuntimeDistribution, compute *protocol.ComputeTelemetry, gpus []protocol.GPU, allocations []protocol.ElasticIndexedAllocation) error {
	if distribution == nil || !runtimeSupportsRPC(distribution) || compute == nil || !compute.CUDAInitialized || compute.CUDADriverAPI < distribution.MinCUDADriverAPI || len(allocations) == 0 {
		return fmt.Errorf("elastic participant runtime or driver unavailable")
	}
	for _, local := range allocations {
		a := local.Allocation
		if a.RuntimeID != distribution.ID || a.Backend != "CUDA" {
			return fmt.Errorf("elastic participant runtime mismatch")
		}
		matches := 0
		for _, device := range compute.CUDADevices {
			if !strings.EqualFold(device.UUID, a.DeviceID) {
				continue
			}
			matches++
			if device.ComputeMajor < distribution.MinComputeMajor || (device.ComputeMajor >= 12 && distribution.CUDAToolkit < 12080) || device.MemoryBytes != a.TotalBytes {
				return fmt.Errorf("elastic participant GPU capacity or runtime changed")
			}
			resource, valid := protocol.PhysicalGPUResourceID(device.PhysicalIdentity())
			if !valid || resource != a.ResourceID {
				return fmt.Errorf("elastic participant physical GPU identity changed")
			}
			physicalMatches := 0
			for _, other := range compute.CUDADevices {
				otherID, valid := protocol.PhysicalGPUResourceID(other.PhysicalIdentity())
				if valid && otherID == resource {
					physicalMatches++
				}
				if protocol.ComparePhysicalGPUIdentity(device.PhysicalIdentity(), other.PhysicalIdentity()) == protocol.GPUIdentityConflict {
					return fmt.Errorf("contradictory elastic CUDA identity")
				}
			}
			if physicalMatches != 1 {
				return fmt.Errorf("ambiguous elastic physical GPU")
			}
			memoryMatches := 0
			for _, gpu := range gpus {
				if !strings.EqualFold(gpu.UUID, device.UUID) || !strings.EqualFold(gpu.Backend, "CUDA") {
					continue
				}
				memoryMatches++
				if gpu.VRAMFreeMB == 0 || gpu.VRAMFreeMB > gpu.VRAMTotalMB || gpu.VRAMTotalMB > (16*1024*1024*1024*1024)/inferenceMiB {
					return fmt.Errorf("invalid elastic GPU memory telemetry")
				}
				free := gpu.VRAMFreeMB * inferenceMiB
				if free > device.MemoryBytes {
					free = device.MemoryBytes
				}
				if free < a.RequiredBytes {
					return fmt.Errorf("insufficient live elastic GPU memory")
				}
			}
			if memoryMatches != 1 {
				return fmt.Errorf("ambiguous elastic GPU memory telemetry")
			}
		}
		if matches != 1 {
			return fmt.Errorf("missing or ambiguous elastic CUDA GPU")
		}
	}
	return nil
}

// Internal executor only. Caller owns the Worker-wide admission lease and
// maintenance gate for its entire lifetime; on uncertain cleanup, quarantine
// the Worker rather than returning it to the available pool. Not wired to
// dispatch or the authenticated control endpoint in R5.5.4.
func (n *NetworkManager) executeElasticRPCParticipant(parent context.Context, dataDir string, job *protocol.Job, nodeID string, limits protocol.ElasticComputeLimits, policy *protocol.ElasticRuntimePolicy, onReady func(context.Context) error) (bool, error) {
	if parent == nil || n == nil || onReady == nil {
		return true, fmt.Errorf("invalid elastic participant executor")
	}
	if err := validateElasticCUDAJobAssignment(job, nodeID, limits, time.Now()); err != nil {
		return true, err
	}
	if job.Type != protocol.JobElasticRPCParticipant {
		return true, fmt.Errorf("invalid elastic participant job type")
	}
	ctx, cancel := context.WithDeadline(parent, job.ExpiresAt.Add(-30*time.Second))
	defer cancel()
	if err := ctx.Err(); err != nil {
		return true, err
	}
	if err := drainInferenceManagers(); err != nil {
		return false, err
	}
	distribution, _, err := resolveRPCRuntime(ctx, dataDir, job.RuntimeID)
	if err != nil {
		return true, err
	}
	if err := policy.VerifyDistribution(distribution); err != nil {
		return true, err
	}

	compute := runIsolatedCUDAProbe(ctx)
	if err := ctx.Err(); err != nil {
		return true, err
	}
	gpus := detectGPUs()
	if err := ctx.Err(); err != nil {
		return true, err
	}
	if err := validateElasticParticipantInventory(distribution, &compute, gpus, job.Elastic.Local); err != nil {
		return true, err
	}
	hooks := elasticParticipantHooks{
		start: func(ctx context.Context, local protocol.ElasticIndexedAllocation) (*elasticParticipantProcess, error) {
			p, port, err := startRPCParticipantProcess(ctx, dataDir, local.Allocation.RuntimeID, local.Allocation.DeviceID)
			if p == nil {
				return nil, err
			}
			return &elasticParticipantProcess{port: port, done: p.Done(), stop: func() { p.Stop() }, wait: func() error { _, e := p.Wait(); return e }, ready: func(ctx context.Context) error { return waitRPCProcessReady(ctx, p, port) }}, err
		},
		proxy: func(ctx context.Context, ports map[int]int) (*elasticParticipantProxy, error) {
			p, err := n.startElasticRPCParticipantProxy(ctx, job, nodeID, limits, ports)
			if p == nil {
				return nil, err
			}
			return &elasticParticipantProxy{done: p.done, close: p.Close}, err
		},
		ready: onReady,
	}
	return runElasticParticipantGroup(ctx, job.Elastic.Local, hooks)
}
