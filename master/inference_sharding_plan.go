package main

import (
	"ai-cluster/protocol"
	"fmt"
)

func resolveShardingRuntime(
	node *protocol.Node,
	runtimeID string,
) (*protocol.RuntimeDistribution, error) {

	if !workerSupportsLocalModelSharding(node) ||
		!inferenceNodeReady(node) {

		return nil, fmt.Errorf(
			"worker does not support local model sharding",
		)
	}

	compute := node.Compute

	if !compute.RuntimeReady ||
		compute.RuntimeID != runtimeID {

		return nil, fmt.Errorf(
			"requested CUDA runtime is not active",
		)
	}

	distribution := masterRuntimeDistribution(
		runtimeID,
	)

	if distribution == nil ||
		distribution.Backend != "CUDA" ||
		distribution.OS != node.OS ||
		distribution.Arch != node.Arch ||
		compute.CUDADriverAPI <
			distribution.MinCUDADriverAPI {

		return nil, fmt.Errorf(
			"incompatible sharding runtime",
		)
	}

	return distribution, nil
}

func authorizeInferenceShardPlan(
	node *protocol.Node,
	modelID string,
	sequence uint64,
	request *protocol.InferenceRequest,
) (*protocol.InferenceShardPlan, error) {

	if request == nil ||
		request.ShardPlan != nil ||
		len(request.ShardGPUUUIDs) == 0 {

		return nil, fmt.Errorf(
			"invalid sharding plan request",
		)
	}

	if err := protocol.ValidateInferenceShardingRequest(
		request,
	); err != nil {
		return nil, err
	}

	if masterModelCatalog == nil ||
		sequence == 0 ||
		sequence != masterModelCatalog.Sequence {

		return nil, fmt.Errorf(
			"invalid model catalog identity",
		)
	}

	distribution := masterModelDistribution(
		modelID,
	)

	if distribution == nil ||
		distribution.DownloadBytes <= 0 ||
		request.ContextTokens >
			distribution.ContextTokens {

		return nil, fmt.Errorf(
			"invalid sharding model distribution",
		)
	}

	runtime, err := resolveShardingRuntime(
		node,
		request.RuntimeID,
	)

	if err != nil {
		return nil, err
	}

	normalizeModelTelemetry(node)

	installed := false

	for _, model := range node.Compute.Models {

		if model.ModelID == modelID &&
			model.CatalogSequence == sequence &&
			model.Installed &&
			model.Verified {

			installed = true
			break
		}
	}

	if !installed {

		return nil, fmt.Errorf(
			"verified sharding model unavailable",
		)
	}

	devices, err := collectInferenceShardDevices(
		node,
		request.ShardGPUUUIDs,
		runtime.MinCUDADriverAPI,
		runtime.MinComputeMajor,
		runtime.CUDAToolkit,
	)

	if err != nil {
		return nil, err
	}

	plan, err := protocol.PlanInferenceLayerSharding(
		uint64(distribution.DownloadBytes),
		request.ContextTokens,
		devices,
	)

	if err != nil {
		return nil, err
	}

	if err := protocol.ValidateInferenceShardInventory(
		plan, devices,
	); err != nil {
		return nil, err
	}

	return plan, nil
}
