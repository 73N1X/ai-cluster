package main

import (
	"ai-cluster/protocol"
	"os"
)

func inferenceJobsEnabled() bool {
	return os.Getenv("CLUSTER_INFERENCE_JOBS") == "1"
}

func vulkanInferenceJobsEnabled() bool {
	return os.Getenv("CLUSTER_VULKAN_INFERENCE_JOBS") == "1"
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

	if !workerMemoryCatalogCompatible(node) {
		return false
	}

	if !inferenceRequestSupported(node, job.Inference) {
		return false
	}

	switch job.Inference.Backend {

	case "":
		// Existing CUDA execution path.

	case "Vulkan":

		if !vulkanInferenceJobsEnabled() {
			return false
		}

	default:
		return false
	}

	if masterModelCatalog == nil ||
		job.CatalogSequence == 0 ||
		job.CatalogSequence != masterModelCatalog.Sequence {
		return false
	}

	if job.Inference.Backend == "Vulkan" {

		if !vulkanInferenceDeviceCompatible(
			node,
			job.Inference,
		) {
			return false
		}

	} else if !inferenceDeviceCompatible(
		node,
		job.Inference,
	) {
		return false
	}

	distribution := masterModelDistribution(job.ModelID)

	if distribution == nil ||
		job.Inference.ContextTokens > distribution.ContextTokens {
		return false
	}

	if job.Inference.BenchmarkProfile != "" {
		if !benchmarkDeviceIdentityCompatible(
			node, job.Inference,
		) {
			return false
		}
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
