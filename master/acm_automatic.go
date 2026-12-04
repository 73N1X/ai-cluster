package main

import (
	"ai-cluster/protocol"
	"context"
	"errors"
	"log"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	acmMaxConcurrentCompactions = 2
	acmCompactionTimeout        = 90 * time.Second
)

var acmCompactionSlots = make(
	chan struct{},
	acmMaxConcurrentCompactions,
)

func acmConfiguredThreshold() int {

	raw := os.Getenv(
		"CLUSTER_COMPACTION_THRESHOLD",
	)

	threshold, err := strconv.Atoi(raw)

	if err != nil ||
		threshold < 50 ||
		threshold > 95 {

		return acmDefaultThreshold
	}

	return threshold
}

func shouldAutomaticallyCompactACM(
	request *protocol.InferenceRequest,
	model *protocol.ModelDistribution,
) bool {

	if request == nil ||
		model == nil ||
		request.BenchmarkProfile != "" ||
		request.Prompt != "" ||
		len(request.Messages) == 0 {

		return false
	}

	contextTokens := model.ContextTokens

	if contextTokens > protocol.MaxInferenceContext {
		contextTokens = protocol.MaxInferenceContext
	}

	budget, err := newACMContextBudget(
		contextTokens,
		request.MaxTokens,
		acmConfiguredThreshold(),
		40,
	)

	if err != nil {
		return false
	}

	if !budget.ShouldCompact(
		estimateACMTriggerTokens(request),
	) {

		return false
	}

	segments, err := segmentACMMessages(
		request,
		acmDefaultRecentTurns,
	)

	if err != nil {
		return false
	}

	_, _, found :=
		selectACMCompactionRange(segments)

	if found {
		return true
	}

	candidates, err := selectACMToolResults(
		request,
		acmDefaultRecentTurns,
	)

	return err == nil && len(candidates) != 0
}

func tryAutomaticACMCompaction(
	ctx context.Context,
	request *protocol.InferenceRequest,
	model *protocol.ModelDistribution,
	compactor *protocol.ModelDistribution,
	runner acmInferenceRunner,
) *protocol.InferenceRequest {

	if !acmCompactionEnabled() ||
		ctx.Err() != nil ||
		ctx.Value(acmCompactionContextKey{}) != nil ||
		compactor == nil ||
		runner == nil {

		return request
	}

	if !shouldAutomaticallyCompactACM(
		request,
		model,
	) {

		return request
	}

	select {

	case acmCompactionSlots <- struct{}{}:

		defer func() {
			<-acmCompactionSlots
		}()

	default:

		log.Print(
			"ACM skipped: compaction capacity unavailable",
		)

		return request
	}

	started := time.Now()

	compactionCtx, cancel :=
		context.WithTimeout(
			ctx,
			acmCompactionTimeout,
		)

	defer cancel()

	compacted, metrics, err :=
		compactACMWorkload(
			compactionCtx,
			request,
			model,
			compactor,
			runner,
		)

	if err != nil {

		// Do not log generated summaries or
		// private conversation contents.

		log.Printf(
			"ACM fallback: elapsed_ms=%d | reason=%s",
			time.Since(started).Milliseconds(),
			acmSafeFailureReason(err),
		)

		return request
	}

	if compacted == request ||
		compacted == nil ||
		ctx.Err() != nil {

		return request
	}

	// Until exact pre-admission tokenization
	// is available, preserve the original
	// execution window.

	compacted.ContextTokens =
		request.ContextTokens

	if err := protocol.ValidateInferenceRequest(
		compacted,
	); err != nil {

		return request
	}

	log.Printf(
		"ACM compacted: model=%s | compactor=%s "+
			"| bytes_before=%d | bytes_after=%d "+
			"| estimated_tokens_before=%d "+
			"| estimated_tokens_after=%d "+
			"| removed_messages=%d "+
			"| compactor_prompt_tokens=%d "+
			"| compactor_generated_tokens=%d "+
			"| context=%d | elapsed_ms=%d | cache_hit=%t "+
			"| tool_results_compacted=%d | tool_cache_hits=%d "+
			"| tool_compactor_calls=%d",
		model.ID,
		metrics.CompactorModel,
		metrics.OriginalBytes,
		metrics.CompactedBytes,
		metrics.OriginalEstimatedTokens,
		metrics.CompactedEstimatedTokens,
		metrics.RemovedMessages,
		metrics.CompactorPromptTokens,
		metrics.CompactorGeneratedTokens,
		compacted.ContextTokens,
		time.Since(started).Milliseconds(),
		metrics.CacheHit,

		metrics.ToolResultsCompacted,
		metrics.ToolCacheHits,
		metrics.ToolCompactorCalls,
	)

	return compacted
}

func acmSafeFailureReason(err error) string {

	if err == nil {
		return "none"
	}

	// Only emit known categories. Never emit arbitrary
	// error text that could contain conversation content.

	message := err.Error()

	switch {

	case message == "incomplete ACM summary":
		return "incomplete_summary"

	case message == "invalid ACM summary structure":
		return "invalid_summary_structure"

	case message == "invalid ACM summary size":
		return "invalid_summary_size"

	case message == "unexpected ACM summary content":
		return "unexpected_summary_content"

	case message == "invalid ACM compaction result":
		return "invalid_compactor_result"

	case strings.HasPrefix(
		message,
		"ACM inference admission failed:",
	):
		return "compactor_admission_failed"

	case errors.Is(err, errACMInternalBudgetExhausted):
		return "internal_budget_exhausted"

	case message == "compacted request still exceeds estimated budget":
		return "compacted_budget_exceeded"

	case message == "ACM failed to reduce estimated context":
		return "non_reducing_summary"

	case errors.Is(err, context.DeadlineExceeded):
		return "deadline_exceeded"

	case errors.Is(err, context.Canceled):
		return "cancelled"

	case isOpenAIContextExceeded(err):
		return "native_context_exceeded"

	default:
		return "other_compaction_failure"
	}
}
