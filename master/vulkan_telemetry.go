package main

import (
	"ai-cluster/protocol"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const vulkanTelemetryTTL = 10 * time.Minute

const vulkanMemoryLimit uint64 = 16 * 1024 * 1024 * 1024 * 1024

var vulkanDriverUUIDPattern = regexp.MustCompile(
	`(?i)^[a-f0-9]{32}$`,
)

var vulkanLUIDPattern = regexp.MustCompile(
	`(?i)^[a-f0-9]{16}$`,
)

var vulkanPCIPattern = regexp.MustCompile(
	`(?i)^[a-f0-9]{4}:[a-f0-9]{2}:[01][a-f0-9]\.[0-7]$`,
)

func normalizeVulkanTelemetry(node *protocol.Node) {
	if node == nil ||
		node.Compute == nil ||
		node.Compute.Vulkan == nil {
		return
	}

	telemetry := node.Compute.Vulkan
	now := time.Now().UTC()

	if telemetry.MeasuredAt.IsZero() ||
		telemetry.MeasuredAt.After(now.Add(5*time.Minute)) ||
		now.Sub(telemetry.MeasuredAt) > vulkanTelemetryTTL ||
		len(telemetry.Error) > 2048 ||
		len(telemetry.Devices) > 32 {

		node.Compute.Vulkan = nil
		return
	}

	if !telemetry.Initialized {
		telemetry.Devices = nil
		return
	}

	if telemetry.InstanceAPIVersion < protocol.VulkanAPIVersion12 ||
		telemetry.InstanceAPIVersion>>29 != 0 {

		telemetry.Initialized = false
		telemetry.Devices = nil
		telemetry.Error = "Invalid Vulkan instance API"
		return
	}

	indexes := make(map[int]bool)

	devices := make(
		[]protocol.VulkanDevice,
		0,
		len(telemetry.Devices),
	)

	for _, device := range telemetry.Devices {

		if indexes[device.Index] ||
			!validVulkanDeviceTelemetry(&device) {
			continue
		}

		indexes[device.Index] = true

		device.UUID = strings.ToLower(device.UUID)
		device.DriverUUID = strings.ToLower(device.DriverUUID)
		device.LUID = strings.ToLower(device.LUID)
		device.PCIBusID = strings.ToLower(device.PCIBusID)

		devices = append(devices, device)
	}

	telemetry.Devices = devices

	if len(devices) == 0 {
		telemetry.Initialized = false
		telemetry.Error = "No valid Vulkan devices"
	}
}

func validVulkanDeviceTelemetry(
	device *protocol.VulkanDevice,
) bool {

	if device.Index < 0 ||
		device.Index >= 32 ||
		device.DeviceType > protocol.VulkanDeviceCPU ||
		len(device.Name) == 0 ||
		len(device.Name) > 256 ||
		!utf8.ValidString(device.Name) ||
		strings.TrimSpace(device.Name) == "" ||
		device.APIVersion == 0 ||
		device.APIVersion>>29 != 0 {
		return false
	}

	if !vulkanDriverUUIDPattern.MatchString(
		device.DriverUUID,
	) {
		return false
	}

	if device.UUID != "" &&
		!cudaDeviceUUID.MatchString(device.UUID) {
		return false
	}

	if device.DeviceLocalBytes > vulkanMemoryLimit ||
		device.MemoryUsageBytes > vulkanMemoryLimit ||
		device.MemoryBudgetBytes > device.DeviceLocalBytes ||
		device.AvailableBudgetBytes > device.MemoryBudgetBytes {
		return false
	}

	if device.MemoryBudgetSupported {

		if device.AvailableBudgetBytes <
			device.MemoryBudgetBytes-
				min(device.MemoryUsageBytes, device.MemoryBudgetBytes) {
			return false
		}

	} else if device.MemoryBudgetBytes != 0 ||
		device.MemoryUsageBytes != 0 ||
		device.AvailableBudgetBytes != 0 {
		return false
	}

	if device.LUIDValid {
		if !vulkanLUIDPattern.MatchString(device.LUID) ||
			device.NodeMask == 0 {
			return false
		}
	} else if device.LUID != "" ||
		device.NodeMask != 0 {
		return false
	}

	if device.PCIBusID != "" &&
		!vulkanPCIPattern.MatchString(device.PCIBusID) {
		return false
	}

	return true
}
