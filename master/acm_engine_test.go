package main

import (
	"ai-cluster/protocol"
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

const acmTestSummaryJSON = `{
    "schema": 1,
    "objective": "Complete the original task",
    "current_state": "The earlier operation succeeded",
    "completed_tasks": ["Old task completed"],
    "pending_tasks": ["Continue current task"]
}`

func TestACMSummaryValidation(t *testing.T) {

	if _, err := decodeACMSummary(
		acmTestSummaryJSON,
	); err != nil {

		t.Fatal(err)
	}

	invalid := []string{
		"",
		"not JSON",
		`{"schema":2,"objective":"x","current_state":"y"}`,
		`{"schema":1,"objective":"","current_state":"y"}`,
		`{"schema":1,"objective":"x","current_state":"y","unknown":true}`,
		acmTestSummaryJSON + " extra output",
		strings.Repeat("x", acmSummaryMaxBytes+1),
	}

	for _, raw := range invalid {

		if _, err := decodeACMSummary(raw); err == nil {
			t.Fatal("invalid summary accepted")
		}
	}
}

func TestACMEngineCompaction(t *testing.T) {

	original := acmTestRequest()

	original.ContextTokens = 32768

	original.Messages[1].Content =
		strings.Repeat("Historical user task. ", 1000)

	original.Messages[2].Content =
		strings.Repeat("Historical assistant result. ", 1000)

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

		if ctx.Value(acmCompactionContextKey{}) == nil {
			t.Fatal("missing recursion protection")
		}

		if request.Stream ||
			len(request.Tools) != 0 ||
			request.BenchmarkProfile != "" {

			t.Fatal("unexpected compactor execution settings")
		}

		if strings.Contains(
			request.Messages[1].Content,
			"Current task",
		) {

			t.Fatal("recent protected turn sent for compaction")
		}

		return &protocol.InferenceResult{
			ModelID:         modelID,
			Text:            acmTestSummaryJSON,
			FinishReason:    "stop",
			PromptTokens:    12000,
			GeneratedTokens: 100,
		}, nil
	}

	compacted, metrics, err :=
		compactACMRequest(
			context.Background(),
			original,
			model,
			model,
			runner,
		)

	if err != nil {
		t.Fatal(err)
	}

	if calls != 1 {
		t.Fatal("unexpected internal inference count")
	}

	if compacted == original ||
		metrics.CompactedBytes >= metrics.OriginalBytes {

		t.Fatal("context not reduced")
	}

	if compacted.ContextTokens >= original.ContextTokens {
		t.Fatal("execution context was not reduced")
	}

	if !reflect.DeepEqual(
		compacted.Messages[0],
		original.Messages[0],
	) {

		t.Fatal("system message changed")
	}

	if !reflect.DeepEqual(
		compacted.Messages[2:],
		original.Messages[3:],
	) {

		t.Fatal("recent turns changed")
	}

	if original.ContextTokens != 32768 ||
		len(original.Messages) != 6 {

		t.Fatal("original request mutated")
	}

	t.Logf(
		"Input bytes: %d -> %d",
		metrics.OriginalBytes,
		metrics.CompactedBytes,
	)

	t.Logf(
		"Estimated input tokens: %d -> %d",
		metrics.OriginalEstimatedTokens,
		metrics.CompactedEstimatedTokens,
	)

	t.Logf(
		"Execution context: %d -> %d",
		original.ContextTokens,
		compacted.ContextTokens,
	)
}

func TestACMEngineFailurePreservesOriginal(t *testing.T) {

	original := acmTestRequest()

	model := &protocol.ModelDistribution{
		ID:            "generic-model",
		ContextTokens: 32768,
	}

	runner := func(
		context.Context,
		string,
		*protocol.InferenceRequest,
	) (*protocol.InferenceResult, error) {

		return nil, fmt.Errorf(
			"simulated compactor failure",
		)
	}

	output, _, err := compactACMRequest(
		context.Background(),
		original,
		model,
		model,
		runner,
	)

	if err == nil || output != original {
		t.Fatal("failed compaction replaced original input")
	}
}

func TestACMEngineRecursionBlocked(t *testing.T) {

	ctx := context.WithValue(
		context.Background(),
		acmCompactionContextKey{},
		true,
	)

	original := acmTestRequest()

	_, _, err := compactACMRequest(
		ctx,
		original,
		nil,
		nil,
		nil,
	)

	if err == nil ||
		!strings.Contains(err.Error(), "recursive") {

		t.Fatal("recursive compaction not blocked")
	}
}

func TestACMCompactorModelConfiguration(t *testing.T) {

	t.Setenv("CLUSTER_COMPACTION_MODEL", "")

	if acmCompactorModelID("requested") != "requested" {
		t.Fatal("default compactor selection failed")
	}

	t.Setenv(
		"CLUSTER_COMPACTION_MODEL",
		"configured-model",
	)

	if acmCompactorModelID("requested") != "configured-model" {
		t.Fatal("configured compactor selection failed")
	}
}
