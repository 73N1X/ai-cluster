package main

import (
	"ai-cluster/protocol"
	"context"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestACMChunkUTF8Integrity(t *testing.T) {

	original := strings.Repeat(
		"Código 日本語 🚀\n", 300,
	)

	chunks, err := splitACMText(
		original,
		1025,
		32,
	)

	if err != nil {
		t.Fatal(err)
	}

	for i, chunk := range chunks {

		if chunk.Index != i ||
			!utf8.ValidString(chunk.Text) ||
			len(chunk.Text) > 1025 {

			t.Fatal("invalid fragment")
		}
	}

	if reconstructACMChunks(chunks) != original {

		t.Fatal("historical data lost during segmentation")
	}
}

func TestACMChunkCapacity(t *testing.T) {

	_, err := splitACMText(
		strings.Repeat("x", 10000),
		1024,
		2,
	)

	if err == nil {
		t.Fatal("fragment limit bypassed")
	}
}

func TestACMHierarchicalSummary(t *testing.T) {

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

		if protocol.UsesInferenceTools(request) ||
			request.Stream {

			t.Fatal("unsafe compactor configuration")
		}

		if err := protocol.ValidateInferenceRequest(
			request,
		); err != nil {

			t.Fatal(err)
		}

		return &protocol.InferenceResult{
			ModelID:         modelID,
			Text:            acmTestSummaryJSON,
			FinishReason:    "stop",
			PromptTokens:    100,
			GeneratedTokens: 50,
		}, nil
	}

	result, err := summarizeACMHierarchically(
		context.Background(),
		strings.Repeat(
			"Historical source data.\n",
			2000,
		),
		model,
		runner,
	)

	if err != nil {
		t.Fatal(err)
	}

	if calls < 3 {

		t.Fatal(
			"expected fragments and consolidation",
		)
	}

	if result.PromptTokens != calls*100 ||
		result.GeneratedTokens != calls*50 {

		t.Fatal("incorrect hierarchical token accounting")
	}

	t.Logf(
		"Hierarchical inference calls: %d",
		calls,
	)

	t.Log("Fragment consolidation verified")
}

func TestACMHierarchicalFailureIsAtomic(t *testing.T) {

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

		if calls == 2 {

			return nil, fmt.Errorf(
				"simulated fragment failure",
			)
		}

		return &protocol.InferenceResult{
			ModelID:      modelID,
			Text:         acmTestSummaryJSON,
			FinishReason: "stop",
		}, nil
	}

	result, err := summarizeACMHierarchically(
		context.Background(),
		strings.Repeat(
			"Historical data.\n",
			3000,
		),
		model,
		runner,
	)

	if err == nil ||
		result != nil ||
		calls != 2 {

		t.Fatal("partial historical summary accepted")
	}
}

func TestACMInternalInferenceBudget(t *testing.T) {

	calls := 0

	runner := limitACMInternalInference(
		func(
			context.Context,
			string,
			*protocol.InferenceRequest,
		) (*protocol.InferenceResult, error) {

			calls++

			return &protocol.InferenceResult{}, nil
		},
		3,
	)

	for i := 0; i < 3; i++ {

		if _, err := runner(
			context.Background(),
			"generic-model",
			acmTestRequest(),
		); err != nil {

			t.Fatal(err)
		}
	}

	if _, err := runner(
		context.Background(),
		"generic-model",
		acmTestRequest(),
	); err == nil {

		t.Fatal("internal inference budget bypassed")
	}

	if calls != 3 {

		t.Fatal("unexpected number of internal calls")
	}
}

func TestACMHierarchicalCancelledContext(t *testing.T) {

	ctx, cancel := context.WithCancel(
		context.Background(),
	)

	cancel()

	result, err := summarizeACMHierarchically(
		ctx,
		"Historical data",
		nil,
		nil,
	)

	if err != context.Canceled ||
		result != nil {

		t.Fatal("cancelled context was not respected")
	}
}
