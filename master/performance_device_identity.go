package main

import (
	"ai-cluster/protocol"
	"strings"
)

func benchmarkDeviceIdentityCompatible(
	node *protocol.Node,
	request *protocol.InferenceRequest,
) bool {

	if node == nil ||
		node.Compute == nil ||
		request == nil ||
		request.BenchmarkProfile == "" ||
		!protocol.ValidPerformanceBenchmark(request) {

		return false
	}

	compute := node.Compute

	switch request.Backend {

	case "":

		return compute.CUDAInitialized &&
			compute.RuntimeID == request.BenchmarkRuntimeID &&
			compute.CUDADriverAPI == request.BenchmarkDriverAPI

	case "Vulkan":

		if node.Capabilities == nil ||
			!node.Capabilities.MultiBackendPerformance {
			return false
		}

		if !vulkanInferenceDeviceCompatible(node, request) {
			return false
		}

		matches := 0

		for _, device := range compute.Vulkan.Devices {

			if !strings.EqualFold(device.UUID, request.GPUUUID) {
				continue
			}

			matches++

			if device.APIVersion != uint32(request.BenchmarkDriverAPI) ||
				!strings.EqualFold(
					device.DriverUUID,
					request.BenchmarkVulkanDriverUUID,
				) ||
				device.DriverVersion != request.BenchmarkVulkanDriverVersion {

				return false
			}
		}

		return matches == 1

	default:
		return false
	}
}
