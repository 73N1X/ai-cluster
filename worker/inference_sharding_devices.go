package main

import (
	"ai-cluster/protocol"
	"context"
	"fmt"
	"strings"
)

func collectLocalInferenceShardDevices(
	resources *inferenceResources,
	compute *protocol.ComputeTelemetry,
	gpus []protocol.GPU,
	plan *protocol.InferenceShardPlan,
) ([]protocol.InferenceShardDevice, error) {

	if resources == nil ||
		resources.Runtime == nil ||
		resources.Model == nil ||
		compute == nil ||
		resources.Runtime.Backend != "CUDA" {

		return nil, fmt.Errorf(
			"missing CUDA sharding resources",
		)
	}

	if err := protocol.ValidateInferenceShardPlan(
		plan,
	); err != nil {
		return nil, err
	}

	if resources.Model.DownloadBytes <= 0 ||
		uint64(resources.Model.DownloadBytes) !=
			plan.ModelBytes ||
		plan.ContextTokens >
			resources.Model.ContextTokens {

		return nil, fmt.Errorf(
			"sharding model identity mismatch",
		)
	}

	distribution := resources.Runtime

	if !compute.CUDAInitialized ||
		compute.CUDADriverAPI <
			distribution.MinCUDADriverAPI {

		return nil, fmt.Errorf(
			"CUDA driver incompatible with shard runtime",
		)
	}

	const maxBytes uint64 = 16 * 1024 * 1024 * 1024 * 1024

	selected := make(
		[]protocol.InferenceShardDevice,
		0, len(plan.Allocations),
	)

	for _, allocation := range plan.Allocations {

		matches := 0

		var current protocol.InferenceShardDevice

		for _, device := range compute.CUDADevices {

			if !strings.EqualFold(
				device.UUID,
				allocation.GPUUUID,
			) {
				continue
			}

			matches++

			if device.ComputeMajor <
				distribution.MinComputeMajor ||
				(device.ComputeMajor >= 12 &&
					distribution.CUDAToolkit < 12080) {

				return nil, fmt.Errorf(
					"shard GPU incompatible with runtime",
				)
			}

			if device.MemoryBytes == 0 ||
				device.MemoryBytes > maxBytes {

				return nil, fmt.Errorf(
					"invalid shard GPU capacity",
				)
			}

			resourceID, valid :=
				protocol.PhysicalGPUResourceID(
					device.PhysicalIdentity(),
				)

			if !valid ||
				resourceID != allocation.ResourceID {

				return nil, fmt.Errorf(
					"shard GPU physical identity changed",
				)
			}

			physicalMatches := 0

			for _, other := range compute.CUDADevices {

				otherID, valid :=
					protocol.PhysicalGPUResourceID(
						other.PhysicalIdentity(),
					)

				if valid && otherID == resourceID {
					physicalMatches++
				}

				if protocol.ComparePhysicalGPUIdentity(
					device.PhysicalIdentity(),
					other.PhysicalIdentity(),
				) == protocol.GPUIdentityConflict {

					return nil, fmt.Errorf(
						"contradictory CUDA physical identity",
					)
				}
			}

			if physicalMatches != 1 {
				return nil, fmt.Errorf(
					"ambiguous physical CUDA device",
				)
			}

			memoryMatches := 0

			var free uint64

			for _, gpu := range gpus {

				if !strings.EqualFold(
					gpu.UUID, device.UUID,
				) ||
					!strings.EqualFold(
						gpu.Backend, "CUDA",
					) {
					continue
				}

				memoryMatches++

				if gpu.VRAMFreeMB == 0 ||
					gpu.VRAMFreeMB > gpu.VRAMTotalMB ||
					gpu.VRAMTotalMB >
						maxBytes/inferenceMiB {

					return nil, fmt.Errorf(
						"invalid shard GPU memory telemetry",
					)
				}

				free = gpu.VRAMFreeMB * inferenceMiB
			}

			if memoryMatches != 1 {
				return nil, fmt.Errorf(
					"ambiguous shard GPU memory telemetry",
				)
			}

			if free > device.MemoryBytes {
				free = device.MemoryBytes
			}

			current = protocol.InferenceShardDevice{
				GPUUUID:    device.UUID,
				ResourceID: resourceID,
				TotalBytes: device.MemoryBytes,
				FreeBytes:  free,
			}
		}

		if matches != 1 {
			return nil, fmt.Errorf(
				"missing or ambiguous shard GPU",
			)
		}

		selected = append(selected, current)
	}

	if err := protocol.ValidateInferenceShardInventory(
		plan, selected,
	); err != nil {
		return nil, err
	}

	return selected, nil
}

func acquireInferenceShardDevices(
	ctx context.Context,
	resources *inferenceResources,
	plan *protocol.InferenceShardPlan,
) ([]protocol.InferenceShardDevice, int, error) {

	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}

	compute := runIsolatedCUDAProbe(ctx)

	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}

	gpus := detectGPUs()

	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}

	devices, err := collectLocalInferenceShardDevices(
		resources,
		&compute,
		gpus,
		plan,
	)

	if err != nil {
		return nil, 0, err
	}

	return devices, compute.CUDADriverAPI, nil
}
