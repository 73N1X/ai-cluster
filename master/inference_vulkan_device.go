package main

import (
	"ai-cluster/protocol"
	"strings"
	"time"
)

func vulkanInferenceDeviceCompatible(
	node *protocol.Node,
	request *protocol.InferenceRequest,
) bool {

	if node == nil ||
		request == nil ||
		request.Backend != "Vulkan" ||
		node.Capabilities == nil ||
		node.Compute == nil {

		return false
	}

	caps := node.Capabilities

	if !caps.InferenceExecution ||
		!caps.GPUSelection ||
		!caps.NativeVulkanProbe ||
		!caps.MultiRuntimeRegistry ||
		!caps.MultiBackendInference {

		return false
	}

	if !protocol.ValidInferenceGPUUUID(request.GPUUUID) {
		return false
	}

	distribution := masterRuntimeDistribution(
		request.RuntimeID,
	)

	if distribution == nil ||
		distribution.Backend != "Vulkan" {

		return false
	}

	if !protocol.RuntimeHardwareCompatible(
		distribution,
		node.Compute,
		node.OS,
		node.Arch,
	) {
		return false
	}

	telemetry := node.Compute.Vulkan

	if telemetry == nil ||
		!telemetry.Initialized {

		return false
	}

	now := time.Now().UTC()

	if telemetry.MeasuredAt.IsZero() ||
		telemetry.MeasuredAt.After(now.Add(time.Minute)) ||
		now.Sub(telemetry.MeasuredAt) > 10*time.Minute {

		return false
	}

	runtimeReady := false

	for _, state := range node.Compute.Runtimes {

		if state.ID == distribution.ID &&
			state.Backend == "Vulkan" &&
			state.Version == distribution.Version &&
			state.Ready &&
			!state.MeasuredAt.IsZero() &&
			!state.MeasuredAt.After(now.Add(time.Minute)) &&
			now.Sub(state.MeasuredAt) <= 10*time.Minute {

			runtimeReady = true
			break
		}
	}

	if !runtimeReady {
		return false
	}

	matches := 0
	compatible := false

	for _, device := range telemetry.Devices {

		if !strings.EqualFold(
			device.UUID,
			request.GPUUUID,
		) {
			continue
		}

		matches++

		compatible =
			validVulkanDeviceTelemetry(&device) &&
				device.HardwareCandidate() &&
				device.APIVersion >= distribution.MinVulkanAPIVersion &&
				protocol.UniqueVulkanExecutionIdentity(
					device, telemetry.Devices,
				) &&
				vulkanExecutionRuntimeCompatible(
					node, distribution, device,
				) &&
				device.MemoryBudgetSupported &&
				device.DeviceLocalBytes > 0 &&
				device.DriverUUID != "00000000000000000000000000000000"
	}

	return matches == 1 && compatible
}

// PCI-only runtimes retain the existing execution path.
// The first runtime exposing a Windows LUID is Vulkan ac2.
func vulkanExecutionRuntimeCompatible(
	node *protocol.Node,
	distribution *protocol.RuntimeDistribution,
	device protocol.VulkanDevice,
) bool {

	if _, valid := inferenceVulkanPhysicalKey(
		node, device,
	); !valid {

		return false
	}

	if vulkanPCIPattern.MatchString(device.PCIBusID) {
		return true
	}

	return node.OS == "windows" &&
		distribution.ID == "llama-b12674-ac2-vulkan-win-amd64" &&
		workerSupportsVulkanLUID(node.Version)
}
