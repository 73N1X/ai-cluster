package protocol

import (
	"fmt"
	"math/bits"
	"strings"
)

const MaxInferenceShardDevices = 8

const shardMiB uint64 = 1024 * 1024
const shardWorkingMemory uint64 = 768 * shardMiB
const shardContextBytesPerToken uint64 = 128 * 1024
const maxShardDeviceBytes uint64 = 16 * 1024 * 1024 * 1024 * 1024

type InferenceShardDevice struct {
	GPUUUID    string `json:"gpu_uuid"`
	ResourceID string `json:"resource_id"`
	TotalBytes uint64 `json:"total_bytes"`
	FreeBytes  uint64 `json:"free_bytes"`
}

type InferenceShardAllocation struct {
	GPUUUID       string `json:"gpu_uuid"`
	ResourceID    string `json:"resource_id"`
	WeightBytes   uint64 `json:"weight_bytes"`
	RequiredBytes uint64 `json:"required_bytes"`
}

type InferenceShardPlan struct {
	SplitMode          string                     `json:"split_mode"`
	ModelBytes         uint64                     `json:"model_bytes"`
	ContextTokens      int                        `json:"context_tokens"`
	TotalRequiredBytes uint64                     `json:"total_required_bytes"`
	Allocations        []InferenceShardAllocation `json:"allocations"`
}

// PlanInferenceLayerSharding estimates a proportional
// allocation. Actual runtime allocations must still be
// independently verified before generation begins.
func PlanInferenceLayerSharding(
	modelBytes uint64,
	contextTokens int,
	devices []InferenceShardDevice,
) (*InferenceShardPlan, error) {

	if len(devices) < 2 ||
		len(devices) > MaxInferenceShardDevices {

		return nil, fmt.Errorf("invalid shard device count")
	}

	if modelBytes == 0 ||
		modelBytes > maxShardDeviceBytes {

		return nil, fmt.Errorf("invalid model size")
	}

	if contextTokens < MinInferenceContext ||
		contextTokens > MaxInferenceContext {

		return nil, fmt.Errorf("invalid sharding context")
	}

	// Reserve a complete context estimate on every GPU
	// initially, rather than underestimate uneven KV
	// distribution and per-device working buffers.
	overhead := shardWorkingMemory +
		uint64(contextTokens)*shardContextBytesPerToken

	capacities := make([]uint64, len(devices))

	seenUUIDs := make(map[string]bool)
	seenResources := make(map[string]bool)

	var available uint64

	for i, device := range devices {

		uuid := strings.ToLower(device.GPUUUID)

		if !ValidInferenceShardGPUUUID(device.GPUUUID) ||
			!ValidGPUResourceID(device.ResourceID) ||
			seenUUIDs[uuid] ||
			seenResources[device.ResourceID] {

			return nil, fmt.Errorf(
				"invalid or duplicate shard device identity",
			)
		}

		seenUUIDs[uuid] = true
		seenResources[device.ResourceID] = true

		if device.TotalBytes == 0 ||
			device.TotalBytes > maxShardDeviceBytes ||
			device.FreeBytes > device.TotalBytes ||
			device.FreeBytes <= overhead {

			return nil, fmt.Errorf(
				"insufficient or invalid shard device memory",
			)
		}

		capacities[i] = device.FreeBytes - overhead
		available += capacities[i]
	}

	if available < modelBytes {

		return nil, fmt.Errorf(
			"insufficient aggregate GPU memory",
		)
	}

	plan := &InferenceShardPlan{
		SplitMode:     "layer",
		ModelBytes:    modelBytes,
		ContextTokens: contextTokens,
		Allocations: make(
			[]InferenceShardAllocation,
			0, len(devices),
		),
	}

	remainingModel := modelBytes
	remainingCapacity := available

	for i, device := range devices {

		// Use a 128-bit intermediate to avoid overflow
		// while calculating proportional weights.
		hi, lo := bits.Mul64(
			remainingModel,
			capacities[i],
		)

		weight, _ := bits.Div64(
			hi,
			lo,
			remainingCapacity,
		)

		if weight == 0 ||
			weight > capacities[i] {

			return nil, fmt.Errorf(
				"invalid shard allocation",
			)
		}

		required := weight + overhead

		plan.Allocations = append(
			plan.Allocations,
			InferenceShardAllocation{
				GPUUUID:       device.GPUUUID,
				ResourceID:    device.ResourceID,
				WeightBytes:   weight,
				RequiredBytes: required,
			},
		)

		plan.TotalRequiredBytes += required

		remainingModel -= weight
		remainingCapacity -= capacities[i]
	}

	if remainingModel != 0 {
		return nil, fmt.Errorf(
			"incomplete model allocation",
		)
	}

	return plan, nil
}
