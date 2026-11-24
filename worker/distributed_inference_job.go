package main

import (
	"ai-cluster/protocol"
	"time"
)

func isDistributedInferenceJob(
	job protocol.Job,
) bool {

	return job.Type ==
		protocol.JobDistributedInference ||
		job.Type == protocol.JobRPCParticipant
}

func validDistributedInferenceAssignment(
	job protocol.Job,
	nodeID string,
) bool {

	if !isDistributedInferenceJob(job) ||
		job.Distributed == nil ||
		job.WorkerID != nodeID ||
		job.GPUResourceID != "" ||
		!validSecret(job.ID) ||
		!protocol.ValidDistributedInferenceToken(
			job.Distributed.Token,
		) {

		return false
	}

	assignment := job.Distributed
	plan := &assignment.Plan

	expectedRuntimeID := plan.RuntimeID

	if job.Type == protocol.JobRPCParticipant {
		expectedRuntimeID = plan.ParticipantRuntimeID
	}

	if protocol.ValidateDistributedInferencePlan(
		plan,
	) != nil ||
		job.RuntimeID != expectedRuntimeID ||
		!safeRuntimeFilename(job.RuntimeID) ||
		!modelIDPattern.MatchString(job.ModelID) ||
		!safeRuntimeFilename(job.ModelID) ||
		job.CatalogSequence == 0 ||
		job.ExpiresAt.Sub(job.CreatedAt) <= 0 ||
		job.ExpiresAt.Sub(job.CreatedAt) >
			protocol.DistributedInferenceJobLifetime ||
		!time.Now().Before(job.ExpiresAt) {

		return false
	}

	switch job.Type {

	case protocol.JobRPCParticipant:

		return assignment.Role ==
			protocol.DistributedRoleParticipant &&
			nodeID == plan.Participant.NodeID &&
			job.TargetNodeID ==
				plan.Coordinator.NodeID &&
			job.Inference == nil

	case protocol.JobDistributedInference:

		if assignment.Role !=
			protocol.DistributedRoleCoordinator ||
			nodeID != plan.Coordinator.NodeID ||
			job.TargetNodeID !=
				plan.Participant.NodeID ||
			job.Inference == nil {

			return false
		}

		request := job.Inference

		return protocol.ValidateInferenceRequest(
			request,
		) == nil &&
			request.ContextTokens ==
				plan.ContextTokens &&
			protocol.LegacyInferenceLimits(request) &&
			!request.Stream &&
			len(request.Messages) == 0 &&
			request.Backend == "" &&
			request.RuntimeID == "" &&
			request.GPUUUID == "" &&
			request.BenchmarkProfile == "" &&
			request.ShardPlan == nil &&
			len(request.ShardGPUUUIDs) == 0
	}

	return false
}
