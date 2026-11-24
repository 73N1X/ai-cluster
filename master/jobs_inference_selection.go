package main

import (
	"ai-cluster/protocol"
	"os"
)

func inferenceJobsEnabled() bool {
	return os.Getenv("CLUSTER_INFERENCE_JOBS") == "1"
}

func inferenceNodeReady(
	node *protocol.Node,
) bool {

	if !modelNodeReady(node) {
		return false
	}

	return node.Capabilities != nil &&
		node.Capabilities.InferenceExecution
}

func inferenceJobCompatible(
	node *protocol.Node,
	job *protocol.Job,
) bool {

	if !inferenceJobsEnabled() ||
		!inferenceNodeReady(node) ||
		job == nil ||
		job.WorkerID != node.ID ||
		job.TargetNodeID != node.ID ||
		job.RuntimeID != "" ||
		job.ModelID == "" {
		return false
	}

	if protocol.ValidateInferenceRequest(
		job.Inference,
	) != nil {
		return false
	}

	if masterModelCatalog == nil ||
		job.CatalogSequence == 0 ||
		job.CatalogSequence != masterModelCatalog.Sequence {
		return false
	}

	normalizeModelTelemetry(node)

	if node.Compute == nil {
		return false
	}

	for _, model := range node.Compute.Models {
		if model.ModelID == job.ModelID &&
			model.CatalogSequence == job.CatalogSequence &&
			model.Installed &&
			model.Verified {
			return true
		}
	}

	return false
}
