package main

import (
	"ai-cluster/protocol"
)

func isShardedInferenceJob(
	job protocol.Job,
) bool {

	return job.Type == protocol.JobInference &&
		job.Inference != nil &&
		len(job.Inference.ShardGPUUUIDs) != 0
}

func validShardedInferenceAssignment(
	job protocol.Job,
) bool {

	if !isShardedInferenceJob(job) ||
		job.WorkerID == "" ||
		job.TargetNodeID != job.WorkerID ||
		job.Inference.ShardPlan == nil {

		return false
	}

	if err := protocol.ValidateInferenceRequest(
		job.Inference,
	); err != nil {
		return false
	}

	resources, err :=
		protocol.InferenceShardResources(
			job.Inference.ShardPlan,
		)

	if err != nil {
		return false
	}

	return len(resources) >= 2 &&
		job.GPUResourceID == resources[0]
}
