package main

import (
	"ai-cluster/protocol"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

// R5.5.6 must implement these evidence providers against the pinned runtime.
// Never provide a permissive verifier or infer RPC ordinals from allocation
// order alone. This executor is not registered with the job dispatcher.
type elasticCoordinatorVerifier struct {
	enumerate func(context.Context, *inferenceResources, *protocol.ElasticComputePlan, *elasticCUDAExecutionInputs, []string) ([]elasticCoordinatorDevice, error)
	placement func(context.Context, *protocol.ElasticComputePlan, []elasticCoordinatorDevice, string) error
}

func verifyElasticCoordinatorMaskedInventory(compute *protocol.ComputeTelemetry, runtime *protocol.RuntimeDistribution, plan *protocol.ElasticComputePlan, layout *elasticCUDAExecutionLayout) error {
	if compute == nil || runtime == nil || plan == nil || layout == nil || !compute.CUDAInitialized || compute.Error != "" || compute.CUDADriverAPI < runtime.MinCUDADriverAPI || len(compute.CUDADevices) != len(layout.Local) {
		return fmt.Errorf("invalid elastic masked CUDA inventory")
	}
	seen := make(map[int]bool)
	for _, device := range compute.CUDADevices {
		i := device.Index
		if i < 0 || i >= len(layout.Local) || seen[i] {
			return fmt.Errorf("invalid elastic masked CUDA index")
		}
		seen[i] = true
		allocation := plan.Allocations[layout.Local[i].AllocationIndex]
		resourceID, valid := protocol.PhysicalGPUResourceID(device.PhysicalIdentity())
		if !valid || resourceID != allocation.ResourceID || !strings.EqualFold(device.UUID, allocation.DeviceID) || device.MemoryBytes != allocation.TotalBytes || device.ComputeMajor < runtime.MinComputeMajor || (device.ComputeMajor >= 12 && runtime.CUDAToolkit < 12080) {
			return fmt.Errorf("elastic masked CUDA identity or capacity mismatch")
		}
	}
	return nil
}

// Caller owns maintenance and Worker-wide admission for the entire run.
// clean=false requires quarantine, even if an inference result was produced.
// onRunning will be connected to authenticated Master control later.
func (n *NetworkManager) executeElasticCoordinator(parent context.Context, dataDir string, job *protocol.Job, nodeID string, limits protocol.ElasticComputeLimits, verifier elasticCoordinatorVerifier, onRunning func(context.Context) error) (protocol.InferenceResult, bool, error) {
	var empty protocol.InferenceResult
	if parent == nil || n == nil || verifier.enumerate == nil || verifier.placement == nil || onRunning == nil {
		return empty, true, fmt.Errorf("elastic coordinator requires runtime verification and control hooks")
	}
	if err := validateElasticCUDAJobAssignment(job, nodeID, limits, time.Now()); err != nil {
		return empty, true, err
	}
	if job.Type != protocol.JobElasticInference {
		return empty, true, fmt.Errorf("invalid elastic coordinator job type")
	}
	ctx, cancel := context.WithDeadline(parent, job.ExpiresAt.Add(-30*time.Second))
	defer cancel()
	if err := ctx.Err(); err != nil {
		return empty, true, err
	}
	started := time.Now()
	if err := drainInferenceManagers(); err != nil {
		return empty, false, err
	}
	plan := job.Elastic.Plan
	layout, err := buildElasticCUDAExecutionLayout(plan, limits)
	if err != nil {
		return empty, true, err
	}
	resources, err := resolveRequestedInferenceResources(ctx, dataDir, job.ModelID, job.CatalogSequence, job.RuntimeID, "CUDA")
	if err != nil {
		return empty, true, err
	}
	if resources == nil || resources.Runtime == nil || resources.Model == nil || resources.Model.ID != plan.ModelID || resources.Runtime.ID != job.RuntimeID || !runtimeSupportsRPC(resources.Runtime) {
		return empty, true, fmt.Errorf("invalid elastic coordinator resources")
	}
	local := make([]protocol.ElasticIndexedAllocation, 0, len(layout.Local))
	for _, a := range layout.Local {
		local = append(local, protocol.ElasticIndexedAllocation{AllocationIndex: a.AllocationIndex, Allocation: plan.Allocations[a.AllocationIndex]})
	}
	compute := runIsolatedCUDAProbe(ctx)
	if err := ctx.Err(); err != nil {
		return empty, true, err
	}
	if compute.Error != "" {
		return empty, true, fmt.Errorf("elastic coordinator CUDA probe failed")
	}
	gpus := detectGPUs()
	if err := ctx.Err(); err != nil {
		return empty, true, err
	}
	if err := validateElasticParticipantInventory(resources.Runtime, &compute, gpus, local); err != nil {
		return empty, true, err
	}
	hooks := elasticCoordinatorHooks{
		proxies: func(ctx context.Context) (*elasticCoordinatorProxies, error) {
			g, err := n.startElasticRPCCoordinatorProxies(ctx, job, nodeID, limits)
			if g == nil {
				return nil, err
			}
			h := &elasticCoordinatorProxies{endpoints: g.Endpoints(), close: g.Close}
			for _, p := range g.proxies {
				h.done = append(h.done, p.done)
			}
			return h, err
		},
		start: func(ctx context.Context, endpoints map[int]string) (*elasticCoordinatorServer, bool, error) {
			inputs, err := buildElasticCUDAExecutionInputs(plan, limits, endpoints)
			if err != nil {
				return nil, false, err
			}
			environment := append(runtimeProbeEnvironment(resources.RuntimeDirectory), "CUDA_DEVICE_ORDER=PCI_BUS_ID", "CUDA_VISIBLE_DEVICES="+inputs.CUDAVisibleDevices, "GGML_RPC_NO_RDMA=1")
			masked := runIsolatedCUDAProbeWithEnvironment(ctx, environment)
			if err := ctx.Err(); err != nil {
				return nil, false, err
			}
			if err := verifyElasticCoordinatorMaskedInventory(&masked, resources.Runtime, plan, layout); err != nil {
				return nil, false, err
			}
			devices, err := verifier.enumerate(ctx, resources, plan, inputs, environment)
			if err != nil {
				return nil, errors.Is(err, errElasticRuntimeProbeCleanupUnconfirmed), err
			}
			if _, err := elasticCoordinatorDeviceList(layout, endpoints, devices); err != nil {
				return nil, false, err
			}
			if err := ctx.Err(); err != nil {
				return nil, false, err
			}
			inferenceStartupGate.Lock()
			defer inferenceStartupGate.Unlock()
			port, err := allocateInferencePort()
			if err != nil {
				return nil, false, err
			}
			key, err := generateRPCSessionToken()
			if err != nil {
				return nil, false, err
			}
			config := inferenceServerConfig{Port: port, APIKey: key, ContextTokens: plan.ContextTokens, GPUDevice: 0}
			args, env, err := buildElasticCoordinatorArgs(resources, config, plan, limits, endpoints, devices)
			if err != nil {
				return nil, false, err
			}
			client, err := newInferenceClient(port, key)
			if err != nil {
				return nil, false, err
			}
			output := newInferenceOutputBuffer(inferenceShardingOutputLimit)
			process, err := startSupervisedInferenceProcess(ctx, filepath.Join(resources.RuntimeDirectory, resources.Runtime.Executables["server"]), resources.RuntimeDirectory, args, env, output)
			if process == nil {
				return nil, true, err
			}
			server := &elasticCoordinatorServer{done: process.Done(), stop: process.Stop, wait: func() error { _, e := process.Wait(); return e }}
			server.ready = func(ctx context.Context) error {
				startupCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
				defer cancel()
				ticker := time.NewTicker(time.Second)
				defer ticker.Stop()
				for {
					select {
					case <-startupCtx.Done():
						return startupCtx.Err()
					case <-process.Done():
						return fmt.Errorf("elastic coordinator server exited during startup")
					case <-ticker.C:
						ready, _ := client.health(startupCtx)
						if ready {
							return client.verifyModel(startupCtx, job.ModelID)
						}
					}
				}
			}
			server.placement = func(ctx context.Context) error {
				text, truncated := output.Snapshot()
				if truncated {
					return fmt.Errorf("elastic coordinator placement output truncated")
				}
				return verifier.placement(ctx, plan, devices, strings.ReplaceAll(text, key, "[REDACTED]"))
			}
			server.complete = func(ctx context.Context) (protocol.InferenceResult, error) {
				startupMS := time.Since(started).Milliseconds()
				result, err := client.complete(ctx, job.ModelID, job.RuntimeID, job.Inference)
				if err != nil {
					return protocol.InferenceResult{}, err
				}
				result.Backend = "CUDA"
				result.StartupMS = startupMS
				result.DurationMS = time.Since(started).Milliseconds()
				result.EngineAgeMS = result.DurationMS
				return result, nil
			}
			return server, true, err
		},
		running: onRunning,
	}
	return runElasticCoordinatorGroup(ctx, hooks)
}
