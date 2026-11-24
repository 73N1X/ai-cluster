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

	if e == nil ||
		!e.alive() ||
		request.BenchmarkProfile != "" ||
		ctx.Err() != nil {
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

	runtimeHealth := snapshotRuntimeHealth()

	if !runtimeHealth.Ready ||
		runtimeHealth.ID != e.key.RuntimeID {
		return false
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
	distribution, _, err := loadRuntimeRegistry(
		ctx, dataDir,
	)

	if err != nil ||
		distribution.ID != e.key.RuntimeID {
		return false
	}

	_, installedSequence, err := loadModelRegistry(
		ctx, dataDir, modelID,
	)

	if err != nil || installedSequence != sequence {
		return false
	}

	compute := runIsolatedCUDAProbe(ctx)

	if !compute.CUDAInitialized ||
		compute.CUDADriverAPI != e.gpu.DriverAPI {
		return false
	}

	found := false

	for _, device := range compute.CUDADevices {
		if strings.EqualFold(
			device.UUID, e.gpu.UUID,
		) && device.MemoryBytes == e.gpu.TotalBytes {

			found = true
			break
		}
	}

	if !found {
		return false
	}

	healthy, err := e.client.health(ctx)

	if err != nil || !healthy {
		return false
	}

	return e.client.verifyModel(ctx, modelID) == nil
}
