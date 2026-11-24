package main

import (
	"ai-cluster/protocol"
	"strings"
	"time"
)

func normalizeInferenceEngineTelemetry(
	node *protocol.Node,
) {
	if node == nil || node.Compute == nil {
		return
	}

	compute := node.Compute
	engines := compute.Engines

	compute.Engines = nil

	if len(engines) == 0 {
		return
	}

	if len(engines) > 32 ||
		node.Capabilities == nil ||
		!node.Capabilities.InferenceExecution ||
		!node.Capabilities.GPUSelection ||
		masterModelCatalog == nil {
		return
	}

	now := time.Now().UTC()
	seen := make(map[string]bool)

	physicalCounts := make(map[string]int)

	physicalResource := func(
		engine protocol.InferenceEngineTelemetry,
	) string {

		request := &protocol.InferenceRequest{
			Backend:   engine.Backend,
			RuntimeID: engine.RuntimeID,
			GPUUUID:   engine.GPUUUID,
		}

		resourceID, valid :=
			resolveGPUReservationIdentity(
				node, request,
			)

		if !valid {
			return ""
		}

		return resourceID
	}

	for _, engine := range engines {

		if resourceID := physicalResource(engine); resourceID != "" {
			physicalCounts[resourceID]++
		}
	}

	for _, engine := range engines {

		resourceID := physicalResource(engine)

		if resourceID != "" &&
			physicalCounts[resourceID] > 1 {

			continue
		}

		uuid := strings.ToLower(engine.GPUUUID)

		if seen[uuid] ||
			!validInferenceEngineTelemetry(
				node, &engine, now,
			) {
			continue
		}

		seen[uuid] = true

		engine.GPUUUID = uuid

		compute.Engines = append(
			compute.Engines, engine,
		)
	}
}

func validInferenceEngineTelemetry(
	node *protocol.Node,
	engine *protocol.InferenceEngineTelemetry,
	now time.Time,
) bool {

	compute := node.Compute

	switch engine.State {
	case protocol.InferenceEngineLoading,
		protocol.InferenceEngineBusy,
		protocol.InferenceEngineIdle,
		protocol.InferenceEngineClosing,
		protocol.InferenceEngineFailed:
	default:
		return false
	}

	if !protocol.ValidInferenceGPUUUID(engine.GPUUUID) ||
		engine.CatalogSequence != masterModelCatalog.Sequence ||
		engine.ReusedRequests > engine.CompletedRequests {
		return false
	}

	runtime := masterRuntimeDistribution(engine.RuntimeID)
	model := masterModelDistribution(engine.ModelID)

	if runtime == nil || model == nil {
		return false
	}

	if runtime.Backend != engine.Backend {
		return false
	}

	switch engine.Backend {

	case "CUDA":

		if !compute.CUDAInitialized ||
			!compute.RuntimeReady ||
			engine.RuntimeID != compute.RuntimeID {

			return false
		}

	case "Vulkan":

		if !node.Capabilities.MultiBackendInference {

			return false
		}

		request := &protocol.InferenceRequest{
			Backend:   "Vulkan",
			RuntimeID: engine.RuntimeID,
			GPUUUID:   engine.GPUUUID,
		}

		if !vulkanInferenceDeviceCompatible(node, request) {
			return false
		}

	default:
		return false
	}

	if engine.ContextTokens < protocol.MinInferenceContext ||
		engine.ContextTokens > protocol.MaxInferenceContext ||
		engine.ContextTokens > model.ContextTokens {
		return false
	}

	if engine.CreatedAt.IsZero() ||
		engine.UpdatedAt.IsZero() ||
		engine.UpdatedAt.Before(engine.CreatedAt) ||
		engine.UpdatedAt.After(now.Add(5*time.Minute)) ||
		now.Sub(engine.CreatedAt) > 30*time.Minute {
		return false
	}

	if engine.LastUsedAt != nil {
		if engine.LastUsedAt.Before(engine.CreatedAt) ||
			engine.LastUsedAt.After(engine.UpdatedAt) {
			return false
		}
	}

	if engine.State == protocol.InferenceEngineIdle {
		if engine.LastUsedAt == nil ||
			engine.CompletedRequests == 0 ||
			now.Sub(*engine.LastUsedAt) > 90*time.Second {
			return false
		}
	}

	if engine.State == protocol.InferenceEngineIdle ||
		engine.State == protocol.InferenceEngineBusy {

		if engine.PID == 0 ||
			engine.ModelBufferBytes == 0 {
			return false
		}
	}

	var capacity uint64

	switch engine.Backend {

	case "CUDA":

		for _, device := range compute.CUDADevices {

			if !strings.EqualFold(
				device.UUID, engine.GPUUUID,
			) {
				continue
			}

			if device.ComputeMajor < runtime.MinComputeMajor ||
				compute.CUDADriverAPI < runtime.MinCUDADriverAPI {
				return false
			}

			if device.ComputeMajor >= 12 &&
				runtime.CUDAToolkit < 12080 {
				return false
			}

			capacity = device.MemoryBytes
			break
		}

	case "Vulkan":

		for _, device := range compute.Vulkan.Devices {

			if strings.EqualFold(device.UUID, engine.GPUUUID) {
				capacity = device.DeviceLocalBytes
				break
			}
		}
	}

	if capacity == 0 ||
		capacity > 16*1024*1024*1024*1024 ||
		engine.ModelBufferBytes > capacity ||
		engine.KVBufferBytes > capacity ||
		engine.ComputeBufferBytes > capacity {
		return false
	}

	if engine.ModelBufferBytes+
		engine.KVBufferBytes+
		engine.ComputeBufferBytes > capacity {
		return false
	}

	for _, installed := range compute.Models {
		if installed.ModelID == engine.ModelID &&
			installed.CatalogSequence == engine.CatalogSequence &&
			installed.Installed &&
			installed.Verified {
			return true
		}
	}

	return false
}
