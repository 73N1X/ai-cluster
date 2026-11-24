package main

import (
	"ai-cluster/protocol"
	"fmt"
	"strconv"
	"strings"
)

type inferenceShardingConfig struct {
	DeviceArgument string
	TensorSplit    string
	VisibleDevices string
}

func buildInferenceShardingConfig(
	plan *protocol.InferenceShardPlan,
) (*inferenceShardingConfig, error) {

	if plan == nil ||
		plan.SplitMode != "layer" ||
		len(plan.Allocations) < 2 ||
		len(plan.Allocations) >
			protocol.MaxInferenceShardDevices {

		return nil, fmt.Errorf(
			"invalid inference sharding plan",
		)
	}

	if err := protocol.ValidateInferenceShardPlan(plan); err != nil {
		return nil, err
	}

	devices := make([]string, 0, len(plan.Allocations))
	weights := make([]string, 0, len(plan.Allocations))
	uuids := make([]string, 0, len(plan.Allocations))
	resources := make([]string, 0, len(plan.Allocations))

	seenUUIDs := make(map[string]bool)

	var totalWeight uint64
	var totalRequired uint64

	const maxBytes uint64 = 16 * 1024 * 1024 * 1024 * 1024

	for i, allocation := range plan.Allocations {

		uuid := strings.ToLower(allocation.GPUUUID)

		if !protocol.ValidInferenceShardGPUUUID(
			allocation.GPUUUID,
		) ||
			seenUUIDs[uuid] ||
			allocation.WeightBytes == 0 ||
			allocation.WeightBytes > maxBytes ||
			allocation.RequiredBytes > maxBytes ||
			allocation.RequiredBytes < allocation.WeightBytes {

			return nil, fmt.Errorf(
				"invalid sharding device allocation",
			)
		}

		seenUUIDs[uuid] = true

		devices = append(
			devices, fmt.Sprintf("CUDA%d", i),
		)

		// llama.cpp accepts relative proportions.
		// Avoid rounding allocations down to whole MiB.
		weights = append(
			weights,
			strconv.FormatUint(allocation.WeightBytes, 10),
		)

		uuids = append(
			uuids,
			"GPU-"+strings.TrimPrefix(uuid, "gpu-"),
		)

		resources = append(
			resources,
			allocation.ResourceID,
		)

		totalWeight += allocation.WeightBytes
		totalRequired += allocation.RequiredBytes
	}

	if _, err :=
		protocol.CanonicalGPUResourceGroup(resources); err != nil {

		return nil, err
	}

	if totalWeight != plan.ModelBytes ||
		totalRequired != plan.TotalRequiredBytes {

		return nil, fmt.Errorf(
			"inconsistent sharding allocation totals",
		)
	}

	return &inferenceShardingConfig{
		DeviceArgument: strings.Join(devices, ","),
		TensorSplit:    strings.Join(weights, ","),
		VisibleDevices: strings.Join(uuids, ","),
	}, nil
}

func (c *inferenceShardingConfig) Arguments() []string {

	return []string{
		"--device", c.DeviceArgument,
		"--split-mode", "layer",
		"--tensor-split", c.TensorSplit,
		"--n-gpu-layers", "999",
		"--fit", "off",
	}
}
