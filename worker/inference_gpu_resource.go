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
