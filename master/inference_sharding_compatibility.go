package main

import (
	"ai-cluster/protocol"
)

func shardedInferenceJobCompatible(
	node *protocol.Node,
	job *protocol.Job,
) bool {

	if !workerSupportsLocalModelSharding(node) ||
		!inferenceNodeReady(node) ||
		job == nil ||
		job.Type != protocol.JobInference ||
		job.WorkerID != node.ID ||
		job.TargetNodeID != node.ID ||
		job.RuntimeID != "" ||
		job.Inference == nil {

		return false
	}

	request := job.Inference

	if !inferenceRequestSupported(node, request) {
		return false
	}

	if request.ShardPlan == nil ||
		protocol.ValidateInferenceShardingRequest(
			request,
		) != nil {

		return false
	}

	if masterModelCatalog == nil ||
		job.CatalogSequence == 0 ||
		job.CatalogSequence != masterModelCatalog.Sequence {

		return false
	}

	model := masterModelDistribution(job.ModelID)

	if model == nil ||
		model.DownloadBytes <= 0 ||
		uint64(model.DownloadBytes) !=
			request.ShardPlan.ModelBytes ||
		request.ContextTokens > model.ContextTokens {

		return false
	}

	runtime, err := resolveShardingRuntime(
		node,
		request.RuntimeID,
	)

	if err != nil {
		return false
	}

	devices, err := collectInferenceShardDevices(
		node,
		request.ShardGPUUUIDs,
		runtime.MinCUDADriverAPI,
		runtime.MinComputeMajor,
		runtime.CUDAToolkit,
	)

	if err != nil {
		return false
	}

	if err := protocol.ValidateInferenceShardInventory(
		request.ShardPlan,
		devices,
	); err != nil {

		return false
	}

	normalizeModelTelemetry(node)

	for _, installed := range node.Compute.Models {

		if installed.ModelID == job.ModelID &&
			installed.CatalogSequence ==
				job.CatalogSequence &&
			installed.Installed &&
			installed.Verified {

			return true
		}
	}

	return false
}
