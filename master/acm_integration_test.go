package main

import (
	"ai-cluster/protocol"
	"context"
	"strings"
	"testing"
)

func TestACMConservativeTrigger(t *testing.T) {

	request := acmToolCompactionFixture()

	estimated := estimateACMInputTokens(request)
	trigger := estimateACMTriggerTokens(request)

	if trigger <= estimated {
		t.Fatal("activation estimate is not conservative")
	}

	t.Logf(
		"Planning estimate=%d | activation estimate=%d",
		estimated,
		trigger,
	)
}

func TestACMToolHierarchicalOverflow(t *testing.T) {

	original := acmToolCompactionFixture()

	model := &protocol.ModelDistribution{
		ID:            "generic-model",
		ContextTokens: 32768,
	}

	calls := 0

	runner := func(
		ctx context.Context,
		modelID string,
		request *protocol.InferenceRequest,
	) (*protocol.InferenceResult, error) {

		calls++

		if ctx.Value(
			acmCompactionContextKey{},
		) == nil {
			t.Fatal("missing internal execution guard")
		}

		if protocol.UsesInferenceTools(request) {
			t.Fatal("compactor cannot execute tools")
		}

		if calls == 1 {
			return nil, errOpenAIContextExceeded
		}

		return &protocol.InferenceResult{
			ModelID:         modelID,
			Text:            acmTestSummaryJSON,
			FinishReason:    "stop",
			PromptTokens:    100,
			GeneratedTokens: 50,
		}, nil
	}

	compacted, metrics, err :=
		compactACMToolResults(
			context.Background(),
			original,
			model,
			model,
			runner,
		)

	if err != nil {
		t.Fatal(err)
	}

	if calls < 3 ||
		metrics.CompactedResults != 2 {

		t.Fatalf(
			"hierarchical fallback failed: calls=%d metrics=%+v",
			calls,
			metrics,
		)
	}

	if compacted.Messages[4].ToolCallID !=
		original.Messages[4].ToolCallID {

		t.Fatal("tool identity changed")
	}

	if !strings.HasPrefix(
		compacted.Messages[4].Content,
		"[Compacted historical tool result;",
	) {
		t.Fatal("historical result not compacted")
	}

	if err := protocol.ValidateInferenceRequest(
		compacted,
	); err != nil {
		t.Fatal(err)
	}

	t.Log("Native context overflow fallback verified")
	t.Log("Hierarchical tool compaction verified")
	t.Log("Tool identities preserved")
}

func TestACMToolHierarchyBudgetExhaustion(t *testing.T) {

	original := acmToolCompactionFixture()

	model := &protocol.ModelDistribution{
		ID:            "generic-model",
		ContextTokens: 32768,
	}

	calls := 0

	runner := limitACMInternalInference(
		func(
			context.Context,
			string,
			*protocol.InferenceRequest,
		) (*protocol.InferenceResult, error) {

			calls++

			return nil, errOpenAIContextExceeded
		},
		1,
	)

	compacted, metrics, err :=
		compactACMToolResults(
			context.Background(),
			original,
			model,
			model,
			runner,
		)

	if err != nil {
		t.Fatal(err)
	}

	if compacted != original ||
		metrics.CompactedResults != 0 ||
		calls != 1 {

		t.Fatal("inference exhaustion corrupted history")
	}

	t.Log("Global inference budget preserved")
	t.Log("Original history preserved on exhaustion")
}
