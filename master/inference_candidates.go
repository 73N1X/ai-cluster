package main

import (
	"ai-cluster/protocol"
	"strings"
	"time"
)

func inferenceCandidateRequest(
	candidate inferenceCandidate,
	request *protocol.InferenceRequest,
) *protocol.InferenceRequest {

	selected := *request

	selected.GPUUUID = candidate.GPUUUID

	switch candidate.Backend {

	case "CUDA":
		// Preserve the existing CUDA execution path.
		selected.Backend = ""
		selected.RuntimeID = ""

	case "Vulkan":
		selected.Backend = "Vulkan"
		selected.RuntimeID = candidate.RuntimeID
	}

	return &selected
}

func inferenceCandidateCompatible(
	node *protocol.Node,
	candidate inferenceCandidate,
	modelID string,
	sequence uint64,
	request *protocol.InferenceRequest,
) bool {

	job := protocol.Job{
		Type: protocol.JobInference,

		WorkerID:     node.ID,
		TargetNodeID: node.ID,

		ModelID:         modelID,
		CatalogSequence: sequence,

		Inference: inferenceCandidateRequest(
			candidate, request,
		),
	}

	return inferenceJobCompatible(node, &job)
}

func inferenceCUDAFreeBytes(
	node *protocol.Node,
	device protocol.CUDADevice,
) uint64 {

	var free uint64
	matches := 0

	for _, gpu := range node.GPUs {

		if !strings.EqualFold(gpu.Backend, "CUDA") ||
			!strings.EqualFold(gpu.UUID, device.UUID) {
			continue
		}

		matches++

		if gpu.VRAMFreeMB > gpu.VRAMTotalMB ||
			gpu.VRAMFreeMB > 16*1024*1024 {

			return 0
		}

		free = gpu.VRAMFreeMB * 1024 * 1024
	}

	if matches != 1 {
		return 0
	}

	if free > device.MemoryBytes {
		free = device.MemoryBytes
	}

	return free
}

func discoverInferenceCandidates(
	node *protocol.Node,
	model *protocol.ModelDistribution,
	sequence uint64,
	request *protocol.InferenceRequest,
	now time.Time,
) []inferenceCandidate {

	return discoverInferenceCandidatesWithPolicy(
		node, model, sequence, request, now, false,
	)
}

func discoverInferenceCandidatesWithPolicy(
	node *protocol.Node,
	model *protocol.ModelDistribution,
	sequence uint64,
	request *protocol.InferenceRequest,
	now time.Time,
	preemptionOnly bool,
) []inferenceCandidate {

	if node == nil ||
		model == nil ||
		model.DownloadBytes <= 0 ||
		uint64(model.DownloadBytes) > maxInferenceGPUBytes ||
		request == nil ||
		request.BenchmarkProfile != "" ||
		protocol.ValidateInferenceRequest(request) != nil ||
		request.ContextTokens > model.ContextTokens ||
		!inferenceNodeReady(node) ||
		node.Compute == nil ||
		node.Capabilities == nil ||
		!node.Capabilities.GPUSelection {

		return nil
	}

	compute := node.Compute

	required, err := estimateWorkerInferenceMemory(
		node,
		model,
		request.ContextTokens,
	)

	if err != nil {
		return nil
	}

	candidates := make([]inferenceCandidate, 0)

	appendCandidate := func(candidate inferenceCandidate) {

		if candidate.TotalBytes < required ||
			candidate.TotalBytes > maxInferenceGPUBytes {

			return
		}

		if !inferenceCandidateCompatible(
			node, candidate,
			model.ID, sequence, request,
		) {
			return
		}

		candidate.Resident = inferenceResidentMatch(
			node,
			candidate,
			model.ID,
			sequence,
			request.ContextTokens,
			now,
		)

		if !preemptionOnly &&
			!candidate.Resident &&
			candidate.FreeBytes < required {

			return
		}

		candidates = append(candidates, candidate)
	}

	// =====================================================
	// CUDA
	// =====================================================

	runtime := masterRuntimeDistribution(
		compute.RuntimeID,
	)

	if runtime != nil &&
		runtime.Backend == "CUDA" &&
		compute.RuntimeReady &&
		compute.CUDAInitialized &&
		compute.CUDADriverAPI >= runtime.MinCUDADriverAPI {

		for _, device := range compute.CUDADevices {

			if !protocol.ValidInferenceGPUUUID(device.UUID) ||
				device.ComputeMajor < runtime.MinComputeMajor ||
				device.MemoryBytes < required {

				continue
			}

			if device.ComputeMajor >= 12 &&
				runtime.CUDAToolkit < 12080 {
				continue
			}

			matches := 0

			for _, other := range compute.CUDADevices {
				if strings.EqualFold(other.UUID, device.UUID) {
					matches++
				}
			}

			if matches != 1 {
				continue
			}

			candidate := inferenceCandidate{
				WorkerID:  node.ID,
				GPUUUID:   device.UUID,
				Backend:   "CUDA",
				RuntimeID: runtime.ID,

				DriverAPI: compute.CUDADriverAPI,

				PhysicalKey: inferencePhysicalKey(
					node.ID,
					"CUDA",
					device.PhysicalIdentity(),
				),

				FreeBytes: inferenceCUDAFreeBytes(
					node, device,
				),

				TotalBytes: device.MemoryBytes,
			}

			appendCandidate(candidate)
		}
	}

	// =====================================================
	// VULKAN
	// =====================================================

	if !vulkanInferenceJobsEnabled() ||
		!node.Capabilities.MultiBackendInference ||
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

			key, valid := inferenceVulkanPhysicalKey(
				node, device,
			)

			if !valid {
				continue
			}

			candidate := inferenceCandidate{
				WorkerID:  node.ID,
				GPUUUID:   device.UUID,
				Backend:   "Vulkan",
				RuntimeID: distribution.ID,

				DriverAPI: int(device.APIVersion),

				DriverUUID: device.DriverUUID,

				DriverVersion: device.DriverVersion,

				PhysicalKey: key,

				FreeBytes: device.AvailableBudgetBytes,

				TotalBytes: device.DeviceLocalBytes,
			}

			appendCandidate(candidate)
		}
	}

	return candidates
}
