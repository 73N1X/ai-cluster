package main

import (
	"ai-cluster/protocol"
	"strings"
	"time"
)

func validResidentVulkanIdentity(
	gpu *inferenceGPUSelection,
	telemetry *protocol.VulkanTelemetry,
) bool {

	if gpu == nil ||
		gpu.Backend != "Vulkan" ||
		telemetry == nil ||
		!telemetry.Initialized ||
		!protocol.ValidInferenceGPUUUID(gpu.UUID) {

		return false
	}

	now := time.Now()

	if telemetry.MeasuredAt.IsZero() ||
		telemetry.MeasuredAt.After(now.Add(time.Minute)) ||
		now.Sub(telemetry.MeasuredAt) > time.Minute {

		return false
	}

	matches := 0

	for _, device := range telemetry.Devices {

		if !strings.EqualFold(device.UUID, gpu.UUID) {
			continue
		}

		matches++

		if !device.HardwareCandidate() ||
			!sameSelectedVulkanIdentity(gpu, device) ||
			!protocol.UniqueVulkanExecutionIdentity(
				device, telemetry.Devices,
			) ||
			!strings.EqualFold(device.DriverUUID, gpu.VulkanDriverUUID) ||
			device.DriverVersion != gpu.VulkanDriverVersion ||
			device.APIVersion != uint32(gpu.DriverAPI) ||
			device.DeviceLocalBytes != gpu.TotalBytes ||
			!device.MemoryBudgetSupported {

			return false
		}
	}

	return matches == 1
}
