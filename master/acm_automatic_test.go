package main

import (
	"ai-cluster/protocol"
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func acmLargeTestRequest() *protocol.InferenceRequest {

	request := acmTestRequest()

	request.ContextTokens = 32768
	request.MaxTokens = 4096

	request.Messages[1].Content =
		strings.Repeat("Historical task. ", 3000)

	request.Messages[2].Content =
		strings.Repeat("Historical result. ", 3000)

	return request
}

func TestACMAutomaticThreshold(t *testing.T) {

	t.Setenv("CLUSTER_COMPACTION_THRESHOLD", "80")

	model := &protocol.ModelDistribution{
		ID:            "generic-model",
		ContextTokens: 32768,
	}

	if shouldAutomaticallyCompactACM(
		acmTestRequest(),
		model,
	) {

		t.Fatal("small request selected for compaction")
	}

	if !shouldAutomaticallyCompactACM(
		acmLargeTestRequest(),
		model,
	) {

		t.Fatal("large request not selected for compaction")
	}

	t.Setenv("CLUSTER_COMPACTION_THRESHOLD", "101")

	if acmConfiguredThreshold() != acmDefaultThreshold {
		t.Fatal("invalid threshold accepted")
	}
}

func TestACMAutomaticDisabled(t *testing.T) {

	t.Setenv("CLUSTER_CONTEXT_COMPACTION", "0")

	request := acmLargeTestRequest()

	model := &protocol.ModelDistribution{
		ID:            "generic-model",
		ContextTokens: 32768,
	}

	runner := func(
		context.Context,
		string,
		*protocol.InferenceRequest,
	) (*protocol.InferenceResult, error) {

		t.Fatal("disabled ACM executed inference")
		return nil, nil
	}

	result := tryAutomaticACMCompaction(
		context.Background(),
		request,
		model,
		model,
		runner,
	)

	if result != request {
		t.Fatal("disabled ACM modified request")
	}
}

func TestACMAutomaticFallback(t *testing.T) {

	t.Setenv("CLUSTER_CONTEXT_COMPACTION", "1")
	t.Setenv("CLUSTER_COMPACTION_THRESHOLD", "80")

	request := acmLargeTestRequest()

	model := &protocol.ModelDistribution{
		ID:            "generic-model",
		ContextTokens: 32768,
	}

	calls := 0

	runner := func(
		context.Context,
		string,
		*protocol.InferenceRequest,
	) (*protocol.InferenceResult, error) {

		calls++

		return nil, fmt.Errorf(
			"simulated unavailable compactor",
		)
	}

	result := tryAutomaticACMCompaction(
		context.Background(),
		request,
		model,
		model,
		runner,
	)

	if result != request ||
		calls != 1 {

		t.Fatal("invalid ACM fallback behavior")
	}

	if len(acmCompactionSlots) != 0 {
		t.Fatal("compaction reservation leaked")
	}
}

func TestACMParallelToolHistoryProtected(t *testing.T) {

	request := acmTestRequest()

	first := protocol.InferenceToolCall{
		ID:   "call_001",
		Type: "function",
		Function: protocol.InferenceFunctionCall{
			Name:      "read_file",
			Arguments: `{"path":"first.go"}`,
		},
	}

	second := first

	second.ID = "call_002"
	second.Function.Arguments =
		`{"path":"second.go"}`

	request.Messages = append(
		[]protocol.InferenceMessage{
			request.Messages[0],
			request.Messages[1],
			request.Messages[2],
			{
				Role:    "user",
				Content: "Read both files",
			},
			{
				Role: "assistant",
				ToolCalls: []protocol.InferenceToolCall{
					first,
					second,
				},
			},
			{
				Role:       "tool",
				ToolCallID: second.ID,
				Content:    "Second file content",
			},
			{
				Role:       "tool",
				ToolCallID: first.ID,
				Content:    "First file content",
			},
		},
		request.Messages[3:]...,
	)

	segments, err := segmentACMMessages(
		request,
		2,
	)

	if err != nil {
		t.Fatal(err)
	}

	start, end, found :=
		selectACMCompactionRange(segments)

	if !found ||
		start != 1 ||
		end != 3 {

		t.Fatalf(
			"unexpected tool-aware range: %d:%d",
			start,
			end,
		)
	}

	compacted, err := applyACMSummary(
		request,
		segments,
		"Earlier task completed.",
	)

	if err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(
		compacted.Messages[2:],
		request.Messages[3:],
	) {

		t.Fatal("protected tool history modified")
	}

	if err := protocol.ValidateInferenceToolHistory(
		compacted,
	); err != nil {

		t.Fatal(err)
	}

	t.Log("Parallel tool calls preserved")
	t.Log("Tool result identifiers preserved")
	t.Log("Original tool result ordering preserved")
}
