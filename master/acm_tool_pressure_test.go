package main

import (
	"ai-cluster/protocol"
	"context"
	"reflect"
	"strings"
	"testing"
)

func acmPressureFixture() *protocol.InferenceRequest {
	request := acmSingleTurnAgentFixture()

	request.ContextTokens = 32768
	request.MaxTokens = 4096

	// No ordinary historical candidates.
	request.Messages[3].Content = "Metadata verified."
	request.Messages[4].Content = "Historical file reviewed."
	request.Messages[7].Content = "Configuration verified."

	// Large fixed context and one oversized recent result.
	request.Messages[0].Content = strings.Repeat(
		"Preserve the original project instructions. ", 700,
	)

	request.Messages[9].Content = strings.Repeat(
		"Latest source code and diagnostic evidence. ", 1950,
	)

	request.Messages[10].Content = "Parallel result preserved."

	return request
}

func TestACMPressureSelectOversizedRecentResult(t *testing.T) {
	request := acmPressureFixture()

	if err := protocol.ValidateInferenceRequest(request); err != nil {
		t.Fatal(err)
	}

	if estimateACMInputTokens(request) <=
		request.ContextTokens-request.MaxTokens {
		t.Fatal("fixture does not produce severe pressure")
	}

	candidates, err := selectACMToolResults(request, 2)

	if err != nil {
		t.Fatal(err)
	}

	if len(candidates) != 1 || candidates[0].Index != 9 {
		t.Fatalf("incorrect emergency selection: %+v", candidates)
	}
}

func TestACMPressureProtectRecentWhenBudgetFits(t *testing.T) {
	request := acmPressureFixture()

	request.Messages[0].Content = "Preserve original instructions."

	request.Messages[9].Content = strings.Repeat(
		"Recent source code. ", 600,
	)

	if estimateACMInputTokens(request) >
		request.ContextTokens-request.MaxTokens {
		t.Fatal("fixture unexpectedly exceeds budget")
	}

	candidates, err := selectACMToolResults(request, 2)

	if err != nil {
		t.Fatal(err)
	}

	if len(candidates) != 0 {
		t.Fatal("recent output selected without severe pressure")
	}
}

func TestACMPressureHistoricalPriority(t *testing.T) {
	request := acmSingleTurnAgentFixture()

	request.MaxTokens = 4096

	if estimateACMInputTokens(request) <=
		request.ContextTokens-request.MaxTokens {
		t.Fatal("fixture does not produce severe pressure")
	}

	candidates, err := selectACMToolResults(request, 2)

	if err != nil {
		t.Fatal(err)
	}

	if len(candidates) != 2 ||
		candidates[0].Index != 4 ||
		candidates[1].Index != 3 {
		t.Fatalf("historical priority changed: %+v", candidates)
	}
}

func TestACMPressureSystemBearingTurnProtected(t *testing.T) {
	request := acmPressureFixture()

	request.Messages = append(
		request.Messages,
		protocol.InferenceMessage{
			Role:    "system",
			Content: "Additional protected instructions.",
		},
	)

	candidates, err := selectACMToolResults(request, 2)

	if err != nil {
		t.Fatal(err)
	}

	if len(candidates) != 0 {
		t.Fatal("system-bearing turn selected")
	}
}

func TestACMPressureReplacementPreservesHistory(t *testing.T) {
	request := acmPressureFixture()

	original := append(
		[]protocol.InferenceMessage(nil),
		request.Messages...,
	)

	compacted, err := applyACMToolResultSummaries(
		request,
		2,
		[]acmToolResultSummary{
			{
				Index:      9,
				ToolCallID: request.Messages[9].ToolCallID,
				Summary:    acmTestSummaryJSON,
			},
		},
	)

	if err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(request.Messages, original) {
		t.Fatal("original request mutated")
	}

	if len(compacted.Messages) != len(original) {
		t.Fatal("message count changed")
	}

	for i, message := range compacted.Messages {
		expected := original[i]

		if i == 9 {
			if len(message.Content) >= len(expected.Content) {
				t.Fatal("emergency result was not reduced")
			}

			expected.Content = message.Content
		}

		if !reflect.DeepEqual(message, expected) {
			t.Fatalf("unexpected message change at index %d", i)
		}
	}

	if err := protocol.ValidateInferenceRequest(compacted); err != nil {
		t.Fatal(err)
	}

	if compacted.ContextTokens != request.ContextTokens ||
		compacted.MaxTokens != request.MaxTokens {
		t.Fatal("execution budget changed")
	}

	if _, err := applyACMToolResultSummaries(
		request,
		2,
		[]acmToolResultSummary{
			{
				Index:      10,
				ToolCallID: request.Messages[10].ToolCallID,
				Summary:    acmTestSummaryJSON,
			},
		},
	); err == nil {
		t.Fatal("unselected parallel result was replaceable")
	}
}

func TestACMPressureAutomaticActivation(t *testing.T) {
	t.Setenv("CLUSTER_CONTEXT_COMPACTION", "1")
	t.Setenv("CLUSTER_COMPACTION_THRESHOLD", "80")

	request := acmPressureFixture()

	model := &protocol.ModelDistribution{
		ID:            "generic-model",
		ContextTokens: 32768,
	}

	// Keep the compactor input small enough for a direct
	// single-call summary, while retaining pressure.
	request.Messages[0].Content = strings.Repeat("Instruction. ", 6500)
	request.Messages[9].Content = strings.Repeat("Source evidence. ", 2200)

	if err := protocol.ValidateInferenceRequest(request); err != nil {
		t.Fatal(err)
	}

	if !shouldAutomaticallyCompactACM(request, model) {
		t.Fatal("emergency compaction did not activate")
	}

	calls := 0

	runner := func(
		ctx context.Context,
		modelID string,
		internal *protocol.InferenceRequest,
	) (*protocol.InferenceResult, error) {
		calls++

		if protocol.UsesInferenceTools(internal) || internal.Stream {
			t.Fatal("internal compactor can execute tools")
		}

		return &protocol.InferenceResult{
			ModelID:      modelID,
			Text:         acmTestSummaryJSON,
			FinishReason: "stop",
		}, nil
	}

	compacted := tryAutomaticACMCompaction(
		context.Background(),
		request,
		model,
		model,
		runner,
	)

	if compacted == request || calls != 1 {
		t.Fatalf("unexpected emergency execution: calls=%d", calls)
	}

	if protocol.InferenceInputBytes(compacted) >=
		protocol.InferenceInputBytes(request) {
		t.Fatal("emergency compaction did not reduce input")
	}

	if compacted.ContextTokens != request.ContextTokens {
		t.Fatal("execution context changed")
	}
}
