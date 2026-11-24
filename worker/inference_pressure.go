package main

import (
	"ai-cluster/protocol"
	"context"
	"log"
	"strings"
	"time"
)

const (
	inferencePressureInterval        = 5 * time.Second
	inferenceMinimumFreeMiB   uint64 = 1024
)

func inferenceMemoryPressure(
	uuid string,
	gpus []protocol.GPU,
) (pressure bool, measured bool) {

	if uuid == "" {
		return false, false
	}

	for _, gpu := range gpus {
		if !strings.EqualFold(gpu.UUID, uuid) ||
			!strings.EqualFold(gpu.Backend, "CUDA") {
			continue
		}

		if gpu.VRAMTotalMB == 0 ||
			gpu.VRAMFreeMB > gpu.VRAMTotalMB {

			return false, false
		}

		return gpu.VRAMFreeMB <
			inferenceMinimumFreeMiB, true
	}

	return false, false
}

func (m *inferenceEngineManager) checkMemoryPressure(
	ctx context.Context,
) {

	if ctx.Err() != nil || !m.mu.TryLock() {
		return
	}

	if m.engine == nil {
		m.mu.Unlock()
		return
	}

	if !m.engine.alive() {
		if err := m.closeLocked(); err != nil {
			log.Printf("Inference engine cleanup: %v", err)
		}

		m.mu.Unlock()
		return
	}

	engine := m.engine
	generation := m.generation
	gpu := engine.gpu
	uuid := gpu.UUID

	m.mu.Unlock()

	// Hardware detection must not hold the engine lock.
	var pressure, measured bool

	switch effectiveInferenceBackend(gpu.Backend) {

	case "CUDA":

		pressure, measured = inferenceMemoryPressure(
			uuid, detectGPUs(),
		)

	case "Vulkan":

		telemetry := runIsolatedVulkanProbe(ctx)

		if !validResidentVulkanIdentity(&gpu, &telemetry) {

			// Retire idle engines when physical identity
			// can no longer be verified.
			pressure, measured = true, true

		} else {

			pressure, measured = inferenceVulkanMemoryPressure(
				&gpu, &telemetry,
			)
		}

	default:
		pressure, measured = true, true
	}

	if ctx.Err() != nil || !measured || !pressure {
		return
	}

	if !m.mu.TryLock() {
		return
	}

	defer m.mu.Unlock()

	// Discard stale measurements if another request
	// has used or replaced the engine.
	if m.engine != engine ||
		m.generation != generation {
		return
	}

	log.Printf(
		"Inference engine eviction: GPU=%s | reason=memory_pressure",
		uuid,
	)

	if err := m.closeLocked(); err != nil {
		log.Printf("Inference pressure cleanup: %v", err)
	}
}

func runInferencePressureMonitor(ctx context.Context) {
	ticker := time.NewTicker(inferencePressureInterval)

	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return

		case <-ticker.C:
			residentInference.checkMemoryPressure(ctx)

			if residentGPUManagers != nil {

				for _, manager := range residentGPUManagers.Snapshot() {

					if ctx.Err() != nil {
						return
					}

					manager.checkMemoryPressure(ctx)
				}
			}
		}
	}
}
