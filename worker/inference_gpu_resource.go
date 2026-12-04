package main

import (
	"ai-cluster/protocol"
	"fmt"
)

func (m *inferenceEngineManager) verifyGPUResource(
	gpu *inferenceGPUSelection,
) error {

	// Legacy worker-wide exclusive execution.
	if m.resourceID == "" {
		return nil
	}

	if gpu == nil {
		return fmt.Errorf("GPU identity unavailable")
	}

	resourceID, valid :=
		protocol.PhysicalGPUResourceID(
			protocol.PhysicalGPUIdentity{
				UUID:      gpu.UUID,
				PCIBusID:  gpu.PCIBusID,
				LUID:      gpu.LUID,
				LUIDValid: gpu.LUIDValid,
				NodeMask:  gpu.NodeMask,
			},
		)

	if !valid || resourceID != m.resourceID {

		return fmt.Errorf(
			"GPU resource mismatch: expected=%s actual=%s",
			m.resourceID,
			resourceID,
		)
	}

	return nil
}

func selectedVulkanPhysicalIdentity(
	gpu *inferenceGPUSelection,
) protocol.PhysicalGPUIdentity {

	return protocol.PhysicalGPUIdentity{
		UUID:      gpu.UUID,
		PCIBusID:  gpu.PCIBusID,
		LUID:      gpu.LUID,
		LUIDValid: gpu.LUIDValid,
		NodeMask:  gpu.NodeMask,
	}
}

func selectedVulkanExecutionIdentity(
	gpu *inferenceGPUSelection,
) (string, bool) {

	if gpu == nil || gpu.Backend != "Vulkan" {
		return "", false
	}

	return protocol.VulkanExecutionIdentity(
		selectedVulkanPhysicalIdentity(gpu),
	)
}

func sameSelectedVulkanIdentity(
	gpu *inferenceGPUSelection,
	device protocol.VulkanDevice,
) bool {

	expected, expectedValid :=
		selectedVulkanExecutionIdentity(gpu)

	actual, actualValid :=
		protocol.VulkanExecutionIdentity(
			device.PhysicalIdentity(),
		)

	if !expectedValid ||
		!actualValid ||
		expected != actual {

		return false
	}

	return protocol.ComparePhysicalGPUIdentity(
		selectedVulkanPhysicalIdentity(gpu),
		device.PhysicalIdentity(),
	) == protocol.GPUIdentitySame
}
