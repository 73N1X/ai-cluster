package protocol

import (
	"fmt"
	"regexp"
	"strings"
)

var shardCUDAUUIDPattern = regexp.MustCompile(
	`(?i)^GPU-[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`,
)

func ValidInferenceShardGPUUUID(uuid string) bool {
	return shardCUDAUUIDPattern.MatchString(uuid)
}

func ValidateInferenceShardPlan(
	plan *InferenceShardPlan,
) error {

	if plan == nil ||
		plan.SplitMode != "layer" ||
		len(plan.Allocations) < 2 ||
		len(plan.Allocations) > MaxInferenceShardDevices {

		return fmt.Errorf("invalid inference shard plan")
	}

	if plan.ModelBytes == 0 ||
		plan.ModelBytes > maxShardDeviceBytes ||
		plan.ContextTokens < MinInferenceContext ||
		plan.ContextTokens > MaxInferenceContext {

		return fmt.Errorf("invalid shard model configuration")
	}

	overhead := shardWorkingMemory +
		uint64(plan.ContextTokens)*shardContextBytesPerToken

	seenUUIDs := make(map[string]bool)

	resources := make(
		[]string, 0, len(plan.Allocations),
	)

	var weights uint64
	var required uint64

	for _, allocation := range plan.Allocations {

		uuid := strings.ToLower(allocation.GPUUUID)

		if !ValidInferenceShardGPUUUID(allocation.GPUUUID) ||
			seenUUIDs[uuid] ||
			allocation.WeightBytes == 0 ||
			allocation.WeightBytes > maxShardDeviceBytes ||
			allocation.RequiredBytes > maxShardDeviceBytes ||
			allocation.RequiredBytes !=
				allocation.WeightBytes+overhead {

			return fmt.Errorf("invalid shard allocation")
		}

		seenUUIDs[uuid] = true

		resources = append(
			resources, allocation.ResourceID,
		)

		weights += allocation.WeightBytes
		required += allocation.RequiredBytes
	}

	if _, err := CanonicalGPUResourceGroup(
		resources,
	); err != nil {
		return err
	}

	if weights != plan.ModelBytes ||
		required != plan.TotalRequiredBytes {

		return fmt.Errorf("invalid shard allocation totals")
	}

	return nil
}

func InferenceShardResources(
	plan *InferenceShardPlan,
) ([]string, error) {

	if err := ValidateInferenceShardPlan(
		plan,
	); err != nil {
		return nil, err
	}

	resources := make(
		[]string, 0, len(plan.Allocations),
	)

	for _, allocation := range plan.Allocations {

		resources = append(
			resources, allocation.ResourceID,
		)
	}

	return CanonicalGPUResourceGroup(resources)
}

func ValidateInferenceShardingRequest(
	request *InferenceRequest,
) error {

	if request == nil {
		return fmt.Errorf("missing inference request")
	}

	if len(request.ShardGPUUUIDs) == 0 {

		if request.ShardPlan != nil {
			return fmt.Errorf(
				"shard plan without requested GPUs",
			)
		}

		return nil
	}

	if len(request.ShardGPUUUIDs) < 2 ||
		len(request.ShardGPUUUIDs) > MaxInferenceShardDevices ||
		request.GPUUUID != "" ||
		request.BenchmarkProfile != "" ||
		request.Backend != "CUDA" ||
		!inferenceRuntimeIDPattern.MatchString(request.RuntimeID) {

		return fmt.Errorf("invalid CUDA sharding request")
	}

	seen := make(map[string]bool)

	for _, uuid := range request.ShardGPUUUIDs {

		key := strings.ToLower(uuid)

		if !ValidInferenceShardGPUUUID(uuid) ||
			seen[key] {

			return fmt.Errorf(
				"invalid or duplicate shard GPU UUID",
			)
		}

		seen[key] = true
	}

	if request.ShardPlan == nil {
		return nil
	}

	if err := ValidateInferenceShardPlan(
		request.ShardPlan,
	); err != nil {
		return err
	}

	if request.ShardPlan.ContextTokens !=
		request.ContextTokens ||
		len(request.ShardPlan.Allocations) !=
			len(request.ShardGPUUUIDs) {

		return fmt.Errorf("shard plan request mismatch")
	}

	for i, allocation := range request.ShardPlan.Allocations {

		if !strings.EqualFold(
			allocation.GPUUUID,
			request.ShardGPUUUIDs[i],
		) {

			return fmt.Errorf("shard device ordering mismatch")
		}
	}

	return nil
}
