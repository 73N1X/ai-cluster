package main

import (
	"ai-cluster/protocol"
	"sort"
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
	workloads := performanceWorkloadsForNode(node)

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

			for _, workload := range workloads {
				request, ok := protocol.PerformanceBenchmarkRequest(
					workload.Profile,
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

		return sortPerformanceCandidates(candidates)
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

			for _, workload := range workloads {
				request, ok :=
					protocol.PerformanceVulkanBenchmarkRequest(
						workload.Profile,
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

				if !device.HardwareCandidate() ||
					!validVulkanDeviceTelemetry(&device) ||
					!device.MemoryBudgetSupported {
					continue
				}

				required, err := estimateWorkerInferenceMemory(
					node,
					model,
					request.ContextTokens,
				)

				if err != nil ||
					device.DeviceLocalBytes < required ||
					device.AvailableBudgetBytes < required {
					continue
				}

				candidates = append(candidates, request)
			}
		}
	}

	return sortPerformanceCandidates(candidates)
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

	required, err := protocol.EstimateSingleGPUInferenceVRAM(
		model,
		contextTokens,
	)

	if err != nil {
		return false
	}

	return device.DeviceLocalBytes >= required &&
		device.AvailableBudgetBytes >= required
}

func sortPerformanceCandidates(
	candidates []*protocol.InferenceRequest,
) []*protocol.InferenceRequest {

	sort.SliceStable(candidates, func(i, j int) bool {
		return candidates[i].ContextTokens <
			candidates[j].ContextTokens
	})

	return candidates
}
