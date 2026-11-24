package main

import (
	"ai-cluster/protocol"
	"strings"
	"time"
)

func inferenceVulkanMemoryPressure(
	gpu *inferenceGPUSelection,
	telemetry *protocol.VulkanTelemetry,
) (pressure bool, measured bool) {

	if gpu == nil ||
		gpu.Backend != "Vulkan" ||
		telemetry == nil ||
		!telemetry.Initialized {

		return false, false
	}

	now := time.Now()

	if telemetry.MeasuredAt.IsZero() ||
		now.Sub(telemetry.MeasuredAt) > time.Minute ||
		telemetry.MeasuredAt.After(now.Add(time.Minute)) {

		return false, false
	}

	matches := 0
	available := uint64(0)

	for _, device := range telemetry.Devices {

		if !strings.EqualFold(
			device.UUID,
			gpu.UUID,
		) {
			continue
		}

		if !strings.EqualFold(
			device.DriverUUID,
			gpu.VulkanDriverUUID,
		) {
			continue
		}

		if device.DriverVersion != gpu.VulkanDriverVersion ||
			device.APIVersion != uint32(gpu.DriverAPI) ||
			device.DeviceLocalBytes != gpu.TotalBytes ||
			!device.MemoryBudgetSupported {

			return false, false
		}

		if device.DeviceLocalBytes == 0 ||
			device.MemoryBudgetBytes > device.DeviceLocalBytes ||
			device.AvailableBudgetBytes > device.MemoryBudgetBytes {

			return false, false
		}

		matches++

		available = device.AvailableBudgetBytes
	}

	if matches != 1 {
		return false, false
	}

	return available <
		inferenceMinimumFreeMiB*inferenceMiB, true
}
