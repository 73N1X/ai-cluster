package main

import (
	"ai-cluster/protocol"
	"strings"
	"time"
)

// Use authoritative native Vulkan records for local Desktop
// telemetry without changing the scheduler inventory.
func desktopGPUInventory(
	legacy []protocol.GPU,
	compute *protocol.ComputeTelemetry,
	now time.Time,
) []protocol.GPU {

	if compute == nil || compute.Vulkan == nil {
		return legacy
	}

	native := compute.Vulkan

	if !native.Initialized ||
		native.MeasuredAt.IsZero() ||
		native.MeasuredAt.After(now) ||
		now.Sub(native.MeasuredAt) > 10*time.Minute {

		return legacy
	}

	isAMD := func(gpu protocol.GPU) bool {
		return strings.EqualFold(gpu.Vendor, "AMD") &&
			strings.EqualFold(gpu.Backend, "Vulkan")
	}

	legacyCount := 0
	missingIdentity := false

	for _, gpu := range legacy {

		if !isAMD(gpu) {
			continue
		}

		legacyCount++

		if strings.TrimSpace(gpu.UUID) == "" {
			missingIdentity = true
		}
	}

	if legacyCount == 0 || !missingIdentity {
		return legacy
	}

	uuidCounts := make(map[string]int)

	for _, device := range native.Devices {
		uuid := normalizedSensorUUID(device.UUID)

		if uuid != "" {
			uuidCounts[uuid]++
		}
	}

	devices := make([]protocol.GPU, 0, legacyCount)
	identities := make(map[string]bool)

	for _, device := range native.Devices {

		if device.VendorID != 0x1002 ||
			device.DeviceType != protocol.VulkanDeviceDiscrete {
			continue
		}

		uuid := normalizedSensorUUID(device.UUID)

		if uuid == "" ||
			uuidCounts[uuid] != 1 ||
			!protocol.ValidInferenceGPUUUID(device.UUID) ||
			!device.MemoryBudgetSupported ||
			device.DeviceLocalBytes < 1048576 ||
			device.MemoryBudgetBytes > device.DeviceLocalBytes ||
			device.AvailableBudgetBytes > device.MemoryBudgetBytes {

			return legacy
		}

		identities[uuid] = true

		devices = append(devices, protocol.GPU{
			Name:    device.Name,
			Vendor:  "AMD",
			Backend: "Vulkan",
			UUID:    device.UUID,

			VRAMTotalMB: device.DeviceLocalBytes / 1048576,
			VRAMFreeMB:  device.AvailableBudgetBytes / 1048576,
		})
	}

	// Never replace a partial or ambiguous inventory.
	if len(devices) != legacyCount {
		return legacy
	}

	for _, gpu := range legacy {

		uuid := normalizedSensorUUID(gpu.UUID)

		if isAMD(gpu) {

			if uuid != "" && !identities[uuid] {
				return legacy
			}

		} else if uuid != "" && identities[uuid] {

			return legacy

		}
	}

	result := make([]protocol.GPU, 0, len(legacy))
	inserted := false

	for _, gpu := range legacy {

		if !isAMD(gpu) {

			result = append(result, gpu)
			continue
		}

		if !inserted {

			result = append(result, devices...)
			inserted = true
		}
	}

	return result
}
