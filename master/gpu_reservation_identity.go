package main

import (
	"ai-cluster/protocol"
	"os"
	"strings"
)

func multiGPUExecutionEnabled() bool {

	return inferenceJobsEnabled() &&
		os.Getenv("CLUSTER_MULTI_GPU_EXECUTION") == "1"
}

func workerSupportsGPUReservations(
	node *protocol.Node,
) bool {

	return multiGPUExecutionEnabled() &&
		node != nil &&
		node.Capabilities != nil &&
		node.Capabilities.MultiGPUExecution &&
		node.Capabilities.GPUSelection &&
		node.Capabilities.InferenceExecution &&
		node.Compute != nil
}

func resolveGPUReservationIdentity(
	node *protocol.Node,
	request *protocol.InferenceRequest,
) (string, bool) {

	if node == nil ||
		node.Compute == nil ||
		request == nil ||
		!protocol.ValidInferenceGPUUUID(request.GPUUUID) {

		return "", false
	}

	var identity protocol.PhysicalGPUIdentity

	matches := 0

	switch request.Backend {

	case "", "CUDA":

		for _, device := range node.Compute.CUDADevices {

			if !strings.EqualFold(
				device.UUID, request.GPUUUID,
			) {
				continue
			}

			identity = device.PhysicalIdentity()
			matches++
		}

	case "Vulkan":

		if node.Compute.Vulkan == nil {
			return "", false
		}

		for _, device := range node.Compute.Vulkan.Devices {

			if !strings.EqualFold(
				device.UUID, request.GPUUUID,
			) {
				continue
			}

			if _, valid := inferenceVulkanPhysicalKey(
				node, device,
			); !valid {
				return "", false
			}

			identity = device.PhysicalIdentity()
			matches++
		}

	default:
		return "", false
	}

	if matches != 1 {
		return "", false
	}

	resourceID, valid :=
		protocol.PhysicalGPUResourceID(identity)

	if !valid {
		return "", false
	}

	// Require a unique device mapping within the selected backend.
	sameResource := 0

	switch request.Backend {

	case "", "CUDA":

		for _, device := range node.Compute.CUDADevices {

			current, valid :=
				protocol.PhysicalGPUResourceID(
					device.PhysicalIdentity(),
				)

			if valid && current == resourceID {
				sameResource++
			}
		}

	case "Vulkan":

		for _, device := range node.Compute.Vulkan.Devices {

			current, valid :=
				protocol.PhysicalGPUResourceID(
					device.PhysicalIdentity(),
				)

			if valid && current == resourceID {
				sameResource++
			}
		}
	}

	if sameResource != 1 {
		return "", false
	}

	// Reject contradictory PCI/LUID identities across
	// the complete known device inventory.
	compatible := func(
		other protocol.PhysicalGPUIdentity,
	) bool {

		comparison := protocol.ComparePhysicalGPUIdentity(
			identity, other,
		)

		if comparison == protocol.GPUIdentityConflict {
			return false
		}

		if strings.EqualFold(identity.UUID, other.UUID) &&
			comparison == protocol.GPUIdentityDifferent {

			return false
		}

		return true
	}

	for _, device := range node.Compute.CUDADevices {

		if !compatible(device.PhysicalIdentity()) {
			return "", false
		}
	}

	if node.Compute.Vulkan != nil {

		for _, device := range node.Compute.Vulkan.Devices {

			if !compatible(device.PhysicalIdentity()) {
				return "", false
			}
		}
	}

	return resourceID, true
}

func inferenceGPUReservation(
	node *protocol.Node,
	request *protocol.InferenceRequest,
) string {

	if !workerSupportsGPUReservations(node) ||
		request == nil ||
		request.BenchmarkProfile != "" {

		return ""
	}

	resourceID, valid :=
		resolveGPUReservationIdentity(node, request)

	if !valid {
		return ""
	}

	return resourceID
}
