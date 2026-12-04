package main

import (
	"ai-cluster/protocol"
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestACMToolEngineCompaction(t *testing.T) {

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

			t.Fatal("missing recursion protection")
		}

		if request.Stream ||
			protocol.UsesInferenceTools(request) {

			t.Fatal("compactor has tool execution enabled")
		}

		history := request.Messages[1].Content

		if strings.Contains(history, "call_recent") ||
			strings.Contains(history, "Recent source file.") {

			t.Fatal("protected tool result sent to compactor")
		}

		return &protocol.InferenceResult{
			ModelID:         modelID,
			Text:            acmTestSummaryJSON,
			FinishReason:    "stop",
			PromptTokens:    4000,
			GeneratedTokens: 150,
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

	if calls != 2 ||
		metrics.CompactedResults != 2 ||
		metrics.CompactorCalls != 2 {

		t.Fatalf(
			"unexpected compaction metrics: %+v",
			metrics,
		)
	}

	if !reflect.DeepEqual(
		compacted.Messages[6:],
		original.Messages[6:],
	) {

		t.Fatal("recent tool history changed")
	}

	if !reflect.DeepEqual(
		compacted.Messages[2],
		original.Messages[2],
	) {

		t.Fatal("original tool calls changed")
	}

	if protocol.InferenceInputBytes(compacted) >=
		protocol.InferenceInputBytes(original) {

		t.Fatal("tool context was not reduced")
	}

	if err := protocol.ValidateInferenceRequest(
		compacted,
	); err != nil {

		t.Fatal(err)
	}

	t.Log("Historical tool outputs summarized")
	t.Log("Original tool identities preserved")
	t.Log("Recent tool results preserved")
}

func TestACMToolEnginePartialFailure(t *testing.T) {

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

		if calls == 1 {

			return nil, fmt.Errorf(
				"simulated tool compactor failure",
			)
		}

		return &protocol.InferenceResult{
			ModelID:      modelID,
			Text:         acmTestSummaryJSON,
			FinishReason: "stop",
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

	if calls != 2 ||
		metrics.CompactedResults != 1 {

		t.Fatalf(
			"unexpected partial result: %+v",
			metrics,
		)
	}

	if compacted.Messages[4].Content !=
		original.Messages[4].Content {

		t.Fatal("failed result was replaced")
	}

	if compacted.Messages[3].Content ==
		original.Messages[3].Content {

		t.Fatal("successful result was not compacted")
	}

	t.Log("Partial compaction failure isolated")
}

func TestACMAutomaticToolOnlyHistory(t *testing.T) {

	t.Setenv(
		"CLUSTER_CONTEXT_COMPACTION",
		"1",
	)

	t.Setenv(
		"CLUSTER_COMPACTION_THRESHOLD",
		"50",
	)

	original := acmToolCompactionFixture()

	original.Messages[3].Content =
		strings.Repeat(
			"Historical second source file. ",
			1200,
		)

	original.Messages[4].Content =
		strings.Repeat(
			"Historical first source file. ",
			1200,
		)

	model := &protocol.ModelDistribution{
		ID:            "generic-model",
		ContextTokens: 32768,
	}

	if !shouldAutomaticallyCompactACM(
		original,
		model,
	) {

		t.Fatal("tool-heavy conversation not selected")
	}

	runner := func(
		ctx context.Context,
		modelID string,
		request *protocol.InferenceRequest,
	) (*protocol.InferenceResult, error) {

		return &protocol.InferenceResult{
			ModelID:      modelID,
			Text:         acmTestSummaryJSON,
			FinishReason: "stop",
		}, nil
	}

	compacted := tryAutomaticACMCompaction(
		context.Background(),
		original,
		model,
		model,
		runner,
	)

	if compacted == original {

		t.Fatal("automatic tool compaction not executed")
	}

	if compacted.ContextTokens != original.ContextTokens {

		t.Fatal("execution context changed")
	}

	if !reflect.DeepEqual(
		compacted.Messages[6:],
		original.Messages[6:],
	) {

		t.Fatal("recent history changed")
	}

	t.Logf(
		"Automatic tool input: %d -> %d bytes",
		protocol.InferenceInputBytes(original),
		protocol.InferenceInputBytes(compacted),
	)
}
