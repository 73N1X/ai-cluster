package main

import (
	"ai-cluster/protocol"
	"time"
)

func normalizePhysicalGPUIdentity(
	node *protocol.Node,
) {

	if node == nil || node.Compute == nil {
		return
	}

	compute := node.Compute

	// Never trust worker-supplied reconciliation results.
	compute.PhysicalGPUMatches = nil

	if compute.Vulkan == nil ||
		!compute.Vulkan.Initialized {

		return
	}

	now := time.Now().UTC()

	if compute.MeasuredAt.IsZero() ||
		now.Sub(compute.MeasuredAt) > 10*time.Minute ||
		compute.MeasuredAt.After(now.Add(5*time.Minute)) {

		return
	}

	if !compute.CUDAInitialized {

		// CUDA may be absent, unavailable or temporarily failed.
		// Do not assume that every Vulkan GPU is independent.

		for _, device := range compute.Vulkan.Devices {

			compute.PhysicalGPUMatches = append(
				compute.PhysicalGPUMatches,
				protocol.VulkanPhysicalMatch{
					VulkanIndex: device.Index,
					VulkanUUID:  device.UUID,
					Status:      "unknown",
				},
			)
		}

		return
	}

	compute.PhysicalGPUMatches =
		protocol.ReconcileVulkanCUDADevices(
			compute.CUDADevices,
			compute.Vulkan.Devices,
		)
}
