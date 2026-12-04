package main

import (
	"ai-cluster/protocol"
	"fmt"
	"strings"
	"time"
)

func selectVulkanInferenceGPU(
	resources *inferenceResources,
	telemetry *protocol.VulkanTelemetry,
	contextTokens int,
	requestedUUID string,
) (*inferenceGPUSelection, error) {

	if resources == nil ||
		resources.Runtime == nil ||
		resources.Model == nil ||
		resources.Runtime.Backend != "Vulkan" ||
		telemetry == nil ||
		!telemetry.Initialized {

		return nil, fmt.Errorf(
			"Vulkan inference resources unavailable",
		)
	}

	if contextTokens < protocol.MinInferenceContext ||
		contextTokens > protocol.MaxInferenceContext ||
		contextTokens > resources.Model.ContextTokens {

		return nil, fmt.Errorf("invalid Vulkan context size")
	}

	now := time.Now()

	if telemetry.MeasuredAt.IsZero() ||
		now.Sub(telemetry.MeasuredAt) > time.Minute ||
		telemetry.MeasuredAt.After(now.Add(time.Minute)) {

		return nil, fmt.Errorf("Vulkan measurements expired")
	}

	minimumAPI := resources.Runtime.MinVulkanAPIVersion

	if minimumAPI < protocol.VulkanAPIVersion12 ||
		telemetry.InstanceAPIVersion>>29 != 0 ||
		telemetry.InstanceAPIVersion < minimumAPI {

		return nil, fmt.Errorf("incompatible Vulkan instance API")
	}

	required := estimateInferenceVRAM(
		resources.Model,
		contextTokens,
	)

	if !protocol.ValidInferenceGPUUUID(requestedUUID) {
		return nil, fmt.Errorf(
			"explicit Vulkan GPU identity required",
		)
	}

	identityCount := 0

	for _, device := range telemetry.Devices {

		if strings.EqualFold(device.UUID, requestedUUID) {
			identityCount++
		}
	}

	if identityCount != 1 {
		return nil, fmt.Errorf(
			"Vulkan GPU identity missing or ambiguous",
		)
	}

	var selected *inferenceGPUSelection

	for _, device := range telemetry.Devices {

		if !device.HardwareCandidate() ||
			!protocol.ValidInferenceGPUUUID(device.UUID) ||
			device.APIVersion>>29 != 0 ||
			device.APIVersion < minimumAPI ||
			device.Index < 0 ||
			device.Index >= 32 {

			continue
		}

		if requestedUUID != "" &&
			!strings.EqualFold(device.UUID, requestedUUID) {

			continue
		}

		if !device.MemoryBudgetSupported ||
			device.DeviceLocalBytes > vulkanMaxMemoryBytes ||
			device.MemoryBudgetBytes > device.DeviceLocalBytes ||
			device.AvailableBudgetBytes > device.MemoryBudgetBytes ||
			device.AvailableBudgetBytes < required {

			continue
		}

		if !protocol.UniqueVulkanExecutionIdentity(
			device, telemetry.Devices,
		) {
			continue
		}

		candidate := &inferenceGPUSelection{
			Backend: "Vulkan",

			PCIBusID: device.PCIBusID,

			LUID:      device.LUID,
			LUIDValid: device.LUIDValid,
			NodeMask:  device.NodeMask,

			DriverAPI: int(device.APIVersion),

			VulkanDriverVersion: device.DriverVersion,
			VulkanDriverUUID:    device.DriverUUID,

			Index: device.Index,
			UUID:  device.UUID,
			Name:  device.Name,

			TotalBytes:    device.DeviceLocalBytes,
			FreeBytes:     device.AvailableBudgetBytes,
			RequiredBytes: required,
		}

		if selected == nil ||
			candidate.FreeBytes > selected.FreeBytes {

			selected = candidate
		}
	}

	if selected == nil {
		return nil, fmt.Errorf(
			"no compatible Vulkan device with sufficient memory budget; estimated requirement=%d MiB",
			required/inferenceMiB,
		)
	}

	return selected, nil
}
