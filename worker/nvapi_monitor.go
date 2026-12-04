package main

import (
	"ai-cluster/ipc"
	"ai-cluster/protocol"
	"ai-cluster/telemetry/identity"
	"ai-cluster/telemetry/registry"

	"strings"
	"time"
)

func (h *hardwareCache) attachNVAPIMonitor(
	result *ipc.HardwareSnapshot,
	devices []protocol.VulkanDevice,
	now time.Time,
) {

	// Preserve legacy behavior when the new
	// experimental provider has not published.
	if len(h.live.nvapi) == 0 {
		return
	}

	for i := range result.GPUs {

		gpu := &result.GPUs[i]

		uuid := normalizedSensorUUID(gpu.UUID)

		if !strings.EqualFold(gpu.Vendor, "NVIDIA") ||
			uuid == "" {

			continue
		}

		gpuMatches := 0

		for _, candidate := range result.GPUs {

			if normalizedSensorUUID(
				candidate.UUID,
			) == uuid {

				gpuMatches++
			}
		}

		if gpuMatches != 1 {
			continue
		}

		var device protocol.VulkanDevice

		matches := 0

		for _, candidate := range devices {

			if normalizedSensorUUID(
				candidate.UUID,
			) == uuid {

				device = candidate
				matches++
			}
		}

		if matches != 1 ||
			device.VendorID != 0x10de ||
			!device.LUIDValid ||
			device.NodeMask != 1 {

			continue
		}

		luid := identity.CanonicalLUID(device.LUID)

		if luid == "" {
			continue
		}

		matches = 0

		for _, candidate := range devices {

			if candidate.LUIDValid &&
				identity.CanonicalLUID(
					candidate.LUID,
				) == luid {

				matches++
			}
		}

		if matches != 1 {
			continue
		}

		var modern *ipc.GPUSensors
		var legacy *ipc.GPUSensors

		modernCount := 0
		legacyCount := 0

		for _, sample := range h.live.nvapi {

			if sample.Source != "NVAPI" ||
				identity.CanonicalLUID(
					sample.AdapterLUID,
				) != luid {

				continue
			}

			modernCount++

			copy := sample
			modern = &copy
		}

		if modernCount != 1 {
			continue
		}

		for _, sample := range h.live.gpus {

			if sample.Source != "NVML" ||
				normalizedSensorUUID(
					sample.UUID,
				) != uuid {

				continue
			}

			legacyCount++

			copy := sample
			legacy = &copy
		}

		if legacyCount > 1 {
			continue
		}

		binding := identity.Binding{
			UUID:     gpu.UUID,
			LUID:     luid,
			VendorID: device.VendorID,
			DeviceID: device.DeviceID,
			NodeMask: device.NodeMask,
			Providers: []string{
				"Vulkan",
				"NVAPI",
			},
		}

		if legacy != nil {

			binding.Providers = append(
				binding.Providers,
				"NVML",
			)
		}

		snapshot, err := registry.MergeNVIDIA(
			binding,
			legacy,
			modern,
			now,
		)

		if err != nil {
			continue
		}

		var view ipc.GPUSensors

		if gpu.Sensors != nil {

			view = *gpu.Sensors

		} else {

			view = ipc.GPUSensors{
				UUID:        gpu.UUID,
				AdapterLUID: luid,
				Source:      "NVIDIA-Monitor",
				MeasuredAt:  snapshot.MeasuredAt,
			}
		}

		view.Monitor = &snapshot

		gpu.Sensors = &view
	}
}
