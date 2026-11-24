package main

import (
	"ai-cluster/protocol"
	"strings"
)

func performanceBenchmarkCandidates(
	node *protocol.Node,
	model *protocol.ModelDistribution,
) []*protocol.InferenceRequest {

	if node == nil ||
		node.Compute == nil ||
		node.Capabilities == nil ||
		model == nil ||
		model.DownloadBytes <= 0 {

		return nil
	}

	compute := node.Compute

	candidates := make(
		[]*protocol.InferenceRequest, 0,
	)

	// =====================================================
	// CUDA
	// =====================================================

	runtime := masterRuntimeDistribution(
		compute.RuntimeID,
	)

	if runtime != nil &&
		runtime.Backend == "CUDA" &&
		compute.CUDAInitialized {

		for _, device := range compute.CUDADevices {

			if device.ComputeMajor < runtime.MinComputeMajor ||
				compute.CUDADriverAPI < runtime.MinCUDADriverAPI {

				continue
			}

			if device.ComputeMajor >= 12 &&
				runtime.CUDAToolkit < 12080 {

				continue
			}

			request, ok := protocol.PerformanceBenchmarkRequest(
				protocol.PerformanceBasicV1,
				strings.ToLower(device.UUID),
				runtime.ID,
				compute.CUDADriverAPI,
			)

			if !ok {
				continue
			}

			if !performanceDeviceMemoryReady(
				node,
				device,
				model,
				request.ContextTokens,
			) {
				continue
			}

			candidates = append(candidates, request)
		}
	}

	// =====================================================
	// VULKAN
	// =====================================================

	if !vulkanInferenceJobsEnabled() ||
		!node.Capabilities.MultiBackendInference ||
		!node.Capabilities.MultiBackendPerformance ||
		!node.Capabilities.NativeVulkanProbe ||
		!node.Capabilities.MultiRuntimeRegistry ||
		compute.Vulkan == nil ||
		!compute.Vulkan.Initialized {

		return candidates
	}

	for _, installed := range compute.Runtimes {

		if !installed.Ready ||
			installed.Backend != "Vulkan" {

			continue
		}

		distribution := masterRuntimeDistribution(
			installed.ID,
		)

		if distribution == nil ||
			distribution.Backend != "Vulkan" {

			continue
		}

		for _, device := range compute.Vulkan.Devices {

			request, ok :=
				protocol.PerformanceVulkanBenchmarkRequest(
					protocol.PerformanceBasicV1,
					strings.ToLower(device.UUID),
					distribution.ID,
					device.APIVersion,
					device.DriverUUID,
					device.DriverVersion,
				)

			if !ok {
				continue
			}

			if !vulkanInferenceDeviceCompatible(
				node, request,
			) {
				continue
			}

			if !performanceVulkanMemoryReady(
				device,
				model,
				request.ContextTokens,
			) {
				continue
			}

			candidates = append(candidates, request)
		}
	}

	return candidates
}

func performanceVulkanMemoryReady(
	device protocol.VulkanDevice,
	model *protocol.ModelDistribution,
	contextTokens int,
) bool {

	if model == nil ||
		model.DownloadBytes <= 0 ||
		uint64(model.DownloadBytes) > vulkanMemoryLimit ||
		contextTokens < protocol.MinInferenceContext ||
		contextTokens > protocol.MaxInferenceContext ||
		!device.HardwareCandidate() ||
		!validVulkanDeviceTelemetry(&device) ||
		!device.MemoryBudgetSupported {

		return false
	}

	const mib uint64 = 1024 * 1024

	required := uint64(model.DownloadBytes) +
		768*mib +
		uint64(contextTokens)*128*1024

	return device.DeviceLocalBytes >= required &&
		device.AvailableBudgetBytes >= required
}
