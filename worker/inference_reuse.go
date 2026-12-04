package main

import (
	"ai-cluster/protocol"
	"context"
	"strings"
	"time"
)

func (m *inferenceEngineManager) canReuseLocked(
	ctx context.Context,
	dataDir string,
	modelID string,
	sequence uint64,
	request *protocol.InferenceRequest,
) bool {

	e := m.engine

	if e != nil && m.verifyGPUResource(&e.gpu) != nil {
		return false
	}

	if e == nil ||
		!e.alive() ||
		request.BenchmarkProfile != "" ||
		ctx.Err() != nil {
		return false
	}

	if effectiveInferenceBackend(e.gpu.Backend) !=
		effectiveInferenceBackend(request.Backend) {

		return false
	}

	if request.RuntimeID != "" &&
		request.RuntimeID != e.key.RuntimeID {

		return false
	}

	key := inferenceEngineKey{
		DataDir:         dataDir,
		ModelID:         modelID,
		CatalogSequence: sequence,
		RuntimeID:       e.key.RuntimeID,
		GPUUUID:         e.key.GPUUUID,
		ContextTokens:   request.ContextTokens,
	}

	if request.GPUUUID != "" {
		key.GPUUUID = request.GPUUUID
	}

	if !m.reusableLocked(key, time.Now()) {
		return false
	}

	if e.gpu.Backend == "Vulkan" {

		ready := false

		for _, installed := range snapshotInstalledRuntimeHealth() {

			if installed.ID == e.key.RuntimeID &&
				installed.Backend == "Vulkan" &&
				installed.Ready {

				ready = true
				break
			}
		}

		if !ready {
			return false
		}

	} else {

		runtimeHealth := snapshotRuntimeHealth()

		if !runtimeHealth.Ready ||
			runtimeHealth.ID != e.key.RuntimeID {
			return false
		}
	}

	modelReady := false

	for _, model := range snapshotModelHealth() {
		if model.ModelID == modelID &&
			model.CatalogSequence == sequence &&
			model.Installed &&
			model.Verified {

			modelReady = true
			break
		}
	}

	if !modelReady {
		return false
	}

	// Verify current registry identity without hashing
	// the entire installed model again.
	if e.gpu.Backend == "Vulkan" {

		distribution, _, err := loadInstalledRuntimeRegistry(
			ctx, dataDir, e.key.RuntimeID,
		)

		if err != nil ||
			distribution.ID != e.key.RuntimeID ||
			distribution.Backend != "Vulkan" {

			return false
		}

	} else {

		distribution, _, err := loadRuntimeRegistry(
			ctx, dataDir,
		)

		if err != nil ||
			distribution.ID != e.key.RuntimeID ||
			distribution.Backend != "CUDA" {

			return false
		}
	}

	_, installedSequence, err := loadModelRegistry(
		ctx, dataDir, modelID,
	)

	if err != nil || installedSequence != sequence {
		return false
	}

	switch effectiveInferenceBackend(e.gpu.Backend) {

	case "CUDA":

		compute := runIsolatedCUDAProbe(ctx)

		if !compute.CUDAInitialized ||
			compute.CUDADriverAPI != e.gpu.DriverAPI {
			return false
		}

		matches := 0

		for _, device := range compute.CUDADevices {

			if !strings.EqualFold(
				device.UUID, e.gpu.UUID,
			) {
				continue
			}

			if device.MemoryBytes != e.gpu.TotalBytes {
				return false
			}

			if m.resourceID != "" {

				current := inferenceGPUSelection{
					UUID:      device.UUID,
					PCIBusID:  device.PCIBusID,
					LUID:      device.LUID,
					LUIDValid: device.LUIDValid,
					NodeMask:  device.NodeMask,
				}

				if m.verifyGPUResource(&current) != nil {
					return false
				}
			}

			matches++
		}

		if matches != 1 {
			return false
		}

	case "Vulkan":

		telemetry := runIsolatedVulkanProbe(ctx)

		if !validResidentVulkanIdentity(&e.gpu, &telemetry) {
			return false
		}

		pressure, measured := inferenceVulkanMemoryPressure(
			&e.gpu, &telemetry,
		)

		if !measured || pressure {
			return false
		}

	default:
		return false
	}

	healthy, err := e.client.health(ctx)

	if err != nil || !healthy {
		return false
	}

	return e.client.verifyModel(ctx, modelID) == nil
}
