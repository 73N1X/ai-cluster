package main

import (
	"ai-cluster/ipc"
	"ai-cluster/protocol"
	"context"
	"encoding/json"
	"sync"
	"time"
)

// Only the heartbeat loop writes this status. IPC reads a consistent snapshot.
type desktopHeartbeat struct {
	mu        sync.RWMutex
	connected bool
	at        time.Time
	latency   int
}

func (h *desktopHeartbeat) record(ok bool, elapsed time.Duration) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.connected = ok
	h.at = time.Now().UTC()
	h.latency = -1
	if ok {
		h.latency = int(elapsed.Milliseconds())
	}
}
func (h *desktopHeartbeat) snapshot(now time.Time) (bool, int, string) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	at := ""
	if !h.at.IsZero() {
		at = h.at.Format(time.RFC3339Nano)
	}
	if !h.connected || h.at.IsZero() || now.Before(h.at) || now.Sub(h.at) > 20*time.Second {
		return false, -1, at
	}
	return true, h.latency, at
}

type ipcWorkerHandler struct {
	master, channel string
	hardware        *hardwareCache
	heartbeat       *desktopHeartbeat
	availability    *availabilityController
	stopController  *workerStopController
}

func (h *ipcWorkerHandler) availabilityController() *availabilityController {
	if h.availability != nil {
		return h.availability
	}

	return workerAvailability
}

func (h *ipcWorkerHandler) Handle(ctx context.Context, method string, params json.RawMessage) (any, *ipc.Error) {
	if ctx.Err() != nil {
		return nil, &ipc.Error{Code: ipc.ErrCodeConnectionClosed, Message: "worker stopping"}
	}
	if method == ipc.MethodStopWorker {
		return h.handleStopRequest(ctx, params)
	}

	if ipc.IsManagementMethod(method) {
		return handleDesktopManagement(
			ctx,
			h.availabilityController(),
			method,
			params,
		)
	}

	switch method {
	case ipc.MethodGetProtocolInfo:
		return &ipc.ProtocolInfo{ProtocolVersion: workerCapabilities().ProtocolVersion, WorkerVersion: Version, IPCVersion: ipc.ProtocolVersion, Channel: h.channel, Master: h.master}, nil
	case ipc.MethodGetWorkerVersion:
		return &ipc.WorkerVersion{Version: Version, ReleaseSequence: releaseSequence, Channel: h.channel}, nil
	case ipc.MethodGetWorkerStatus:
		gpus, _ := h.hardware.snapshot()
		connected, latency, at := h.heartbeat.snapshot(time.Now())
		return &ipc.WorkerStatus{Registered: true, Available: len(gpus) > 0 &&
			h.availabilityController().Accepting(), Connected: connected, LatencyMS: latency, HeartbeatAt: at}, nil
	case ipc.MethodGetConnectionStatus:
		connected, _, _ := h.heartbeat.snapshot(time.Now())
		net := snapshotNetworkTelemetry()
		control := workerControlConnected()
		gpus, compute := h.hardware.snapshot()
		private := net != nil && net.Connected
		verified := false
		if compute != nil {
			for _, m := range compute.Models {
				if m.Installed && m.Verified {
					verified = true
					break
				}
			}
		}
		// Local prerequisites only; Master admission/VRAM reservations remain authoritative.
		ready := h.availabilityController().Accepting() &&
			connected && control && private && len(gpus) > 0 && verified && compute != nil && compute.RuntimeReady && !compute.RuntimeRecoveryPending && !compute.ModelRecoveryPending && workerCapabilities().InferenceExecution
		result := &ipc.ConnectionStatus{HTTPMaster: connected, ControlWS: control, PrivateNetwork: private, InferenceReady: ready}
		if net != nil {
			result.Address = net.Address
			if !net.UpdatedAt.IsZero() {
				result.UpdatedAt = net.UpdatedAt.Format(time.RFC3339Nano)
			}
		}
		return result, nil
	case ipc.MethodGetOperations:

		if !emptyManagementParams(params) {
			return nil, &ipc.Error{
				Code:    ipc.ErrCodeInvalidParams,
				Message: "Invalid operations parameters",
			}
		}

		return localOperations.snapshot(), nil

	case ipc.MethodGetHardwareSnapshot:
		gpus, compute := h.hardware.snapshot()
		result := desktopHardwareSnapshot(gpus, compute)
		h.hardware.attachLiveTelemetry(result)

		result.InferenceUsage = localInferenceUsage.snapshot(
			time.Now(),
		)

		return result, nil
	default:
		return nil, &ipc.Error{Code: ipc.ErrCodeMethodNotFound, Message: "unknown method"}
	}
}

func desktopHardwareSnapshot(gpus []protocol.GPU, c *protocol.ComputeTelemetry) *ipc.HardwareSnapshot {
	result := &ipc.HardwareSnapshot{GPUs: make([]ipc.GPUSnapshot, 0, len(gpus))}
	for _, g := range desktopGPUInventory(gpus, c, time.Now().UTC()) {
		result.GPUs = append(result.GPUs, ipc.GPUSnapshot{Name: g.Name, Vendor: g.Vendor, Backend: g.Backend, VRAMTotalMB: g.VRAMTotalMB, VRAMFreeMB: g.VRAMFreeMB, UUID: g.UUID, DriverVersion: g.DriverVersion, ComputeCapability: g.ComputeCapability})
	}
	if c == nil {
		return result
	}
	snap := &ipc.ComputeSnapshot{RuntimeReady: c.RuntimeReady, CUDAInitialized: c.CUDAInitialized, RuntimeRecoveryPending: c.RuntimeRecoveryPending, ModelRecoveryPending: c.ModelRecoveryPending, Models: make([]ipc.ModelSnapshot, 0, len(c.Models)), Engines: make([]ipc.EngineSnapshot, 0, len(c.Engines))}
	if c.Vulkan != nil {
		snap.VulkanInitialized = c.Vulkan.Initialized
	}
	if !c.MeasuredAt.IsZero() {
		snap.MeasuredAt = c.MeasuredAt.Format(time.RFC3339Nano)
	}
	if c.DiskTotalBytes > 0 {
		total, free := c.DiskTotalBytes/1048576, c.DiskFreeBytes/1048576
		snap.DiskTotalMB = &total
		snap.DiskFreeMB = &free
	}
	for _, m := range c.Models {
		snap.Models = append(snap.Models, ipc.ModelSnapshot{ID: m.ModelID, Revision: m.Revision, Installed: m.Installed, Verified: m.Verified, TotalBytes: m.TotalBytes})
	}
	for _, e := range c.Engines {
		snap.Engines = append(snap.Engines, ipc.EngineSnapshot{State: string(e.State), Backend: e.Backend, GPUUUID: e.GPUUUID, RuntimeID: e.RuntimeID, ModelID: e.ModelID, ContextTokens: e.ContextTokens, CompletedRequests: e.CompletedRequests, ReusedRequests: e.ReusedRequests})
	}
	result.Compute = snap
	return result
}
