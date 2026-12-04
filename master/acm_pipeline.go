package main

import (
	"ai-cluster/protocol"
	"context"
)

func compactACMWorkload(
	ctx context.Context,
	request *protocol.InferenceRequest,
	model *protocol.ModelDistribution,
	compactor *protocol.ModelDistribution,
	runner acmInferenceRunner,
) (
	*protocol.InferenceRequest,
	acmCompactionMetrics,
	error,
) {

	var metrics acmCompactionMetrics
	var toolFailure error

	if ctx.Err() != nil {

		return request, metrics, ctx.Err()
	}

	runner = limitACMInternalInference(
		runner,
		acmMaxInternalInferenceCalls,
	)

	compacted, normalMetrics, normalErr :=
		compactACMRequest(
			ctx,
			request,
			model,
			compactor,
			runner,
		)

	if normalErr != nil ||
		compacted == nil {

		compacted = request

	} else {

		metrics = normalMetrics
	}

	if ctx.Err() != nil {

		return request, metrics, ctx.Err()
	}

	// Preserve the original execution window until
	// exact pre-admission tokenization is available.

	if compacted != request {

		compacted.ContextTokens =
			request.ContextTokens
	}

	if shouldAutomaticallyCompactACM(
		compacted,
		model,
	) {

		toolCompacted, toolMetrics, toolErr :=
			compactACMToolResults(
				ctx,
				compacted,
				model,
				compactor,
				runner,
			)

		if ctx.Err() != nil {

			return request, metrics, ctx.Err()
		}

		toolFailure = toolErr

		if toolErr == nil &&
			toolCompacted != nil {

			compacted = toolCompacted

			metrics.ToolResultsCompacted =
				toolMetrics.CompactedResults

			metrics.ToolCacheHits =
				toolMetrics.CacheHits

			metrics.ToolCompactorCalls =
				toolMetrics.CompactorCalls

			metrics.CompactorPromptTokens +=
				toolMetrics.PromptTokens

			metrics.CompactorGeneratedTokens +=
				toolMetrics.GeneratedTokens
		}
	}

	if compacted == request {

		if toolFailure != nil {
			return request, metrics, toolFailure
		}

		return request, metrics, normalErr
	}

	if err := protocol.ValidateInferenceRequest(
		compacted,
	); err != nil {

		return request, metrics, err
	}

	metrics.OriginalBytes =
		protocol.InferenceInputBytes(request)

	metrics.CompactedBytes =
		protocol.InferenceInputBytes(compacted)

	metrics.OriginalEstimatedTokens =
		estimateACMInputTokens(request)

	metrics.CompactedEstimatedTokens =
		estimateACMInputTokens(compacted)

	metrics.RemovedMessages =
		len(request.Messages) -
			len(compacted.Messages)

	metrics.CompactorModel = compactor.ID

	return compacted, metrics, nil
}
