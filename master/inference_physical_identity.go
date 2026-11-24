package main

import (
	"ai-cluster/protocol"
	"fmt"
	"strings"
)

func inferencePhysicalKey(
	workerID string,
	backend string,
	identity protocol.PhysicalGPUIdentity,
) string {

	prefix := workerID + "/"

	if vulkanPCIPattern.MatchString(
		identity.PCIBusID,
	) {
		return prefix + "pci/" +
			strings.ToLower(identity.PCIBusID)
	}

	if identity.LUIDValid &&
		identity.NodeMask != 0 &&
		identity.LUID != "0000000000000000" &&
		vulkanLUIDPattern.MatchString(identity.LUID) {

		return fmt.Sprintf(
			"%sluid/%s/%d",
			prefix,
			strings.ToLower(identity.LUID),
			identity.NodeMask,
		)
	}

	// Without corroborating physical identity,
	// preserve backend-specific identity.
	return prefix + strings.ToLower(backend) +
		"/" + strings.ToLower(identity.UUID)
}

func inferenceVulkanPhysicalKey(
	node *protocol.Node,
	device protocol.VulkanDevice,
) (string, bool) {

	identity := device.PhysicalIdentity()

	matches := 0
	var key string

	for _, cuda := range node.Compute.CUDADevices {

		comparison := protocol.ComparePhysicalGPUIdentity(
			cuda.PhysicalIdentity(),
			identity,
		)

		switch comparison {

		case protocol.GPUIdentityConflict:
			return "", false

		case protocol.GPUIdentitySame:

			matches++

			key = inferencePhysicalKey(
				node.ID,
				"CUDA",
				cuda.PhysicalIdentity(),
			)

		case protocol.GPUIdentityDifferent:

			if strings.EqualFold(
				cuda.UUID, device.UUID,
			) {
				return "", false
			}

		case protocol.GPUIdentityUnknown:

			if strings.EqualFold(
				cuda.UUID, device.UUID,
			) {
				return "", false
			}
		}
	}

	if matches > 1 {
		return "", false
	}

	if matches == 1 {
		return key, true
	}

	return inferencePhysicalKey(
		node.ID,
		"Vulkan",
		identity,
	), true
}
