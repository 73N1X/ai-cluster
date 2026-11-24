package main

import (
	"ai-cluster/protocol"
	"fmt"
	"os"
	"strings"
)

func localModelShardingEnabled() bool {

	return multiGPUExecutionEnabled() &&
		os.Getenv("CLUSTER_LOCAL_MODEL_SHARDING") == "1"
}

func workerSupportsLocalModelSharding(
	node *protocol.Node,
) bool {

	return localModelShardingEnabled() &&
		workerSupportsGPUReservations(node) &&
		node.Capabilities.LocalModelSharding &&
		node.Compute.CUDAInitialized
}

func collectInferenceShardDevices(
	node *protocol.Node,
	requestedUUIDs []string,
	minDriverAPI int,
	minComputeMajor int,
	cudaToolkit int,
) ([]protocol.InferenceShardDevice, error) {

	if node == nil ||
		node.Compute == nil ||
		!node.Compute.CUDAInitialized ||
		node.Compute.CUDADriverAPI < minDriverAPI {

		return nil, fmt.Errorf(
			"incompatible CUDA driver",
		)
	}

	if len(requestedUUIDs) < 2 ||
		len(requestedUUIDs) >
			protocol.MaxInferenceShardDevices {

		return nil, fmt.Errorf(
			"invalid CUDA shard device count",
		)
	}

	devices := make(
		[]protocol.InferenceShardDevice,
		0, len(requestedUUIDs),
	)

	resources := make(
		[]string, 0, len(requestedUUIDs),
	)

	const mib uint64 = 1024 * 1024
	const maxBytes uint64 = 16 * 1024 * 1024 * 1024 * 1024

	for _, uuid := range requestedUUIDs {

		if !protocol.ValidInferenceShardGPUUUID(uuid) {
			return nil, fmt.Errorf("invalid shard GPU UUID")
		}

		matches := 0

		var selected protocol.InferenceShardDevice

		for _, device := range node.Compute.CUDADevices {

			if !strings.EqualFold(device.UUID, uuid) {
				continue
			}

			matches++

			if int(device.ComputeMajor) < minComputeMajor ||
				(device.ComputeMajor >= 12 &&
					cudaToolkit < 12080) {

				return nil, fmt.Errorf(
					"incompatible CUDA compute capability",
				)
			}

			if device.MemoryBytes == 0 ||
				device.MemoryBytes > maxBytes {

				return nil, fmt.Errorf(
					"invalid CUDA device capacity",
				)
			}

			resourceID, valid :=
				resolveGPUReservationIdentity(
					node,
					&protocol.InferenceRequest{
						Backend: "CUDA",
						GPUUUID: device.UUID,
					},
				)

			if !valid {
				return nil, fmt.Errorf(
					"ambiguous CUDA physical identity",
				)
			}

			memoryMatches := 0

			var free uint64

			for _, gpu := range node.GPUs {

				if !strings.EqualFold(
					gpu.UUID, device.UUID,
				) || !strings.EqualFold(
					gpu.Backend, "CUDA",
				) {
					continue
				}

				memoryMatches++

				if gpu.VRAMFreeMB == 0 ||
					gpu.VRAMFreeMB > gpu.VRAMTotalMB ||
					uint64(gpu.VRAMTotalMB) > maxBytes/mib {

					return nil, fmt.Errorf(
						"invalid CUDA memory telemetry",
					)
				}

				free = uint64(gpu.VRAMFreeMB) * mib
			}

			if memoryMatches != 1 {
				return nil, fmt.Errorf(
					"missing or ambiguous GPU memory telemetry",
				)
			}

			if free > device.MemoryBytes {
				free = device.MemoryBytes
			}

			selected = protocol.InferenceShardDevice{
				GPUUUID:    device.UUID,
				ResourceID: resourceID,
				TotalBytes: device.MemoryBytes,
				FreeBytes:  free,
			}
		}

		if matches != 1 {
			return nil, fmt.Errorf(
				"missing or ambiguous CUDA shard device",
			)
		}

		devices = append(devices, selected)

		resources = append(
			resources, selected.ResourceID,
		)
	}

	if _, err := protocol.CanonicalGPUResourceGroup(
		resources,
	); err != nil {
		return nil, err
	}

	return devices, nil
}
