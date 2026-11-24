package main

import (
	"ai-cluster/protocol"
	"fmt"
	"strings"
)

func verifyMaskedCUDAInventory(
	compute *protocol.ComputeTelemetry,
	plan *protocol.InferenceShardPlan,
) error {

	if err := protocol.ValidateInferenceShardPlan(
		plan,
	); err != nil {
		return err
	}

	if compute == nil ||
		!compute.CUDAInitialized ||
		compute.Error != "" ||
		len(compute.CUDADevices) !=
			len(plan.Allocations) {

		return fmt.Errorf(
			"unexpected masked CUDA inventory",
		)
	}

	seen := make(map[int]bool)

	for _, device := range compute.CUDADevices {

		if device.Index < 0 ||
			device.Index >= len(plan.Allocations) ||
			seen[device.Index] {

			return fmt.Errorf(
				"invalid masked CUDA device index",
			)
		}

		seen[device.Index] = true

		expected := plan.Allocations[device.Index]

		if !strings.EqualFold(
			device.UUID,
			expected.GPUUUID,
		) {

			return fmt.Errorf(
				"masked CUDA UUID mismatch at index %d",
				device.Index,
			)
		}

		resourceID, valid :=
			protocol.PhysicalGPUResourceID(
				device.PhysicalIdentity(),
			)

		if !valid ||
			resourceID != expected.ResourceID {

			return fmt.Errorf(
				"masked CUDA PCI mismatch at index %d",
				device.Index,
			)
		}

		if device.MemoryBytes <
			expected.RequiredBytes {

			return fmt.Errorf(
				"masked CUDA device capacity insufficient",
			)
		}
	}

	return nil
}
