package main

import (
	"ai-cluster/protocol"
	"context"
	"fmt"
)

func runACMInference(
	ctx context.Context,
	modelID string,
	request *protocol.InferenceRequest,
) (*protocol.InferenceResult, error) {

	if ctx.Value(acmCompactionContextKey{}) == nil {

		return nil, fmt.Errorf(
			"unauthorized ACM execution path",
		)
	}

	if request == nil ||
		request.Stream ||
		request.BenchmarkProfile != "" ||
		protocol.UsesInferenceTools(request) {

		return nil, fmt.Errorf(
			"invalid internal compaction request",
		)
	}

	if masterModelDistribution(modelID) == nil {

		return nil, fmt.Errorf(
			"ACM compactor model unavailable",
		)
	}

	job, admissionErr := admitInferenceJob(
		ctx,
		inferenceAdmissionRequest{
			WorkerID:  "auto",
			ModelID:   modelID,
			Inference: request,
		},
	)

	if admissionErr != nil {

		return nil, fmt.Errorf(
			"ACM inference admission failed: %s",
			admissionErr.Message,
		)
	}

	defer requestInferenceCancellation(job)

	executionCtx, cancel := context.WithDeadline(
		ctx,
		job.ExpiresAt,
	)

	defer cancel()

	return awaitOpenAIInference(
		executionCtx,
		job.ID,
	)
}
