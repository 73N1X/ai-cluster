package protocol

import (
	"fmt"
	"strings"
)

type InferenceShardMeasurement struct {
	GPUUUID    string `json:"gpu_uuid"`
	ResourceID string `json:"resource_id"`

	DeviceIndex int `json:"device_index"`
	Layers      int `json:"layers"`

	TotalBytes      uint64 `json:"total_bytes"`
	FreeBeforeBytes uint64 `json:"free_before_bytes"`

	ModelBufferBytes   uint64 `json:"model_buffer_bytes"`
	KVBufferBytes      uint64 `json:"kv_buffer_bytes"`
	ComputeBufferBytes uint64 `json:"compute_buffer_bytes"`
}

func ValidateInferenceShardMeasurements(
	plan *InferenceShardPlan,
	measurements []InferenceShardMeasurement,
) error {

	if plan == nil ||
		plan.SplitMode != "layer" ||
		len(plan.Allocations) < 2 ||
		len(plan.Allocations) > MaxInferenceShardDevices ||
		len(measurements) != len(plan.Allocations) {

		return fmt.Errorf("invalid shard measurement count")
	}

	if err := ValidateInferenceShardPlan(plan); err != nil {
		return err
	}

	resources := make([]string, 0, len(measurements))
	seenUUIDs := make(map[string]bool)

	for i, measurement := range measurements {

		allocation := plan.Allocations[i]

		uuid := strings.ToLower(measurement.GPUUUID)

		if !ValidInferenceShardGPUUUID(measurement.GPUUUID) ||
			seenUUIDs[uuid] ||
			!strings.EqualFold(
				allocation.GPUUUID,
				measurement.GPUUUID,
			) ||
			allocation.ResourceID != measurement.ResourceID ||
			measurement.DeviceIndex != i {

			return fmt.Errorf("shard device identity mismatch")
		}

		seenUUIDs[uuid] = true
		resources = append(resources, measurement.ResourceID)

		if measurement.Layers <= 0 ||
			measurement.Layers > 65536 ||
			measurement.TotalBytes == 0 ||
			measurement.TotalBytes > maxShardDeviceBytes ||
			measurement.FreeBeforeBytes >
				measurement.TotalBytes ||
			measurement.ModelBufferBytes == 0 ||
			measurement.KVBufferBytes == 0 ||
			measurement.ComputeBufferBytes == 0 ||
			measurement.FreeBeforeBytes < allocation.RequiredBytes {

			return fmt.Errorf("invalid shard memory measurement")
		}

		remaining := measurement.FreeBeforeBytes

		for _, size := range []uint64{
			measurement.ModelBufferBytes,
			measurement.KVBufferBytes,
			measurement.ComputeBufferBytes,
		} {

			if size > remaining {

				return fmt.Errorf(
					"shard allocation exceeds available GPU memory",
				)
			}

			remaining -= size
		}
	}

	_, err := CanonicalGPUResourceGroup(resources)

	return err
}
