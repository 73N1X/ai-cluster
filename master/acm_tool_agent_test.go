package main

import (
	"ai-cluster/protocol"
	"context"
	"reflect"
	"strings"
	"testing"
)

// One user turn, three completed tool batches.
// The first and last batches contain parallel calls.
func acmSingleTurnAgentFixture() *protocol.InferenceRequest {

	request := acmToolCompactionFixture()

	call := request.Messages[7].ToolCalls[0]

	request.Messages = append(
		[]protocol.InferenceMessage(nil),
		request.Messages[:6]...,
	)

	request.Messages[3].Content = strings.Repeat(
		"Historical second source file. ", 900,
	)

	request.Messages[4].Content = strings.Repeat(
		"Historical first source file. ", 1200,
	)

	middle := call
	middle.ID = "call_agent_middle"

	latestA := call
	latestA.ID = "call_agent_latest_a"

	latestB := call
	latestB.ID = "call_agent_latest_b"

	request.Messages = append(
		request.Messages,

		protocol.InferenceMessage{
			Role: "assistant",
			ToolCalls: []protocol.InferenceToolCall{
				middle,
			},
		},

		protocol.InferenceMessage{
			Role:       "tool",
			ToolCallID: middle.ID,
			Content: strings.Repeat(
				"Recent intermediate output. ", 150,
			),
		},

		protocol.InferenceMessage{
			Role: "assistant",
			ToolCalls: []protocol.InferenceToolCall{
				latestA, latestB,
			},
		},

		// Parallel results intentionally arrive in
		// reverse order relative to their calls.
		protocol.InferenceMessage{
			Role:       "tool",
			ToolCallID: latestB.ID,
			Content: strings.Repeat(
				"Latest protected output. ", 1600,
			),
		},

		protocol.InferenceMessage{
			Role:       "tool",
			ToolCallID: latestA.ID,
			Content: strings.Repeat(
				"Latest parallel output. ", 150,
			),
		},
	)

	return request
}

func TestACMAgentSingleTurnSelection(t *testing.T) {

	request := acmSingleTurnAgentFixture()

	if err := protocol.ValidateInferenceRequest(
		request,
	); err != nil {
		t.Fatal(err)
	}

	candidates, err := selectACMToolResults(
		request, 2,
	)

	if err != nil {
		t.Fatal(err)
	}

	if len(candidates) != 2 {
		t.Fatalf(
			"expected two historical results, got %+v",
			candidates,
		)
	}

	if candidates[0].ToolCallID != "call_first" ||
		candidates[1].ToolCallID != "call_second" {

		t.Fatal("incorrect candidate selection or ranking")
	}

	t.Log("Historical parallel results selected")
	t.Log("Latest two complete batches protected")
}

func TestACMAgentRecentBatchProtection(t *testing.T) {

	for _, end := range []int{6, 8} {

		request := acmSingleTurnAgentFixture()

		request.Messages = request.Messages[:end]

		candidates, err := selectACMToolResults(
			request, 2,
		)

		if err != nil {
			t.Fatal(err)
		}

		if len(candidates) != 0 {
			t.Fatal("recent batches were not protected")
		}
	}

	request := acmSingleTurnAgentFixture()

	for _, index := range []int{7, 9, 10} {

		_, err := applyACMToolResultSummaries(
			request,
			2,
			[]acmToolResultSummary{
				{
					Index:      index,
					ToolCallID: request.Messages[index].ToolCallID,
					Summary:    "Unauthorized replacement",
				},
			},
		)

		if err == nil {
			t.Fatalf(
				"protected result replaced: %d",
				index,
			)
		}
	}
}

func TestACMAgentSystemProtection(t *testing.T) {

	request := acmSingleTurnAgentFixture()

	request.Messages = append(
		request.Messages,
		protocol.InferenceMessage{
			Role:    "system",
			Content: "Additional protected instructions.",
		},
	)

	candidates, err := selectACMToolResults(
		request, 2,
	)

	if err != nil {
		t.Fatal(err)
	}

	if len(candidates) != 0 {
		t.Fatal("system-bearing turn selected")
	}
}

func TestACMAgentRejectIncompleteBatch(t *testing.T) {

	request := acmSingleTurnAgentFixture()

	request.Messages = request.Messages[:len(request.Messages)-1]

	if _, err := selectACMToolResults(
		request, 2,
	); err == nil {

		t.Fatal("incomplete parallel batch accepted")
	}
}

func TestACMAgentAutomaticCompaction(t *testing.T) {

	t.Setenv("CLUSTER_CONTEXT_COMPACTION", "1")
	t.Setenv("CLUSTER_COMPACTION_THRESHOLD", "80")

	request := acmSingleTurnAgentFixture()

	original := append(
		[]protocol.InferenceMessage(nil),
		request.Messages...,
	)

	model := &protocol.ModelDistribution{
		ID:            "generic-model",
		ContextTokens: 32768,
	}

	if !shouldAutomaticallyCompactACM(
		request, model,
	) {

		t.Fatal("single-turn workload did not activate ACM")
	}

	calls := 0

	runner := func(
		ctx context.Context,
		modelID string,
		internal *protocol.InferenceRequest,
	) (*protocol.InferenceResult, error) {

		calls++

		if internal.Stream ||
			protocol.UsesInferenceTools(internal) {

			t.Fatal("compactor unexpectedly executes tools")
		}

		if ctx.Value(
			acmCompactionContextKey{},
		) == nil {

			t.Fatal("recursion protection missing")
		}

		history := internal.Messages[1].Content

		for _, protected := range []string{
			"call_agent_middle",
			"call_agent_latest_a",
			"call_agent_latest_b",
			"Latest protected output.",
		} {

			if strings.Contains(history, protected) {
				t.Fatal("protected result sent to compactor")
			}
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

	if compacted == request || calls != 2 {

		t.Fatalf(
			"unexpected compaction: calls=%d",
			calls,
		)
	}

	if !reflect.DeepEqual(request.Messages, original) {
		t.Fatal("original request mutated")
	}

	if len(compacted.Messages) != len(original) {
		t.Fatal("message count changed")
	}

	for i, message := range compacted.Messages {

		expected := original[i]

		if i == 3 || i == 4 {

			if len(message.Content) >= len(expected.Content) {
				t.Fatal("historical content was not reduced")
			}

			if !strings.Contains(
				message.Content,
				"[BEGIN ORIGINAL TOOL DATA]",
			) {

				t.Fatal("hybrid evidence missing")
			}

			// Only Content is authorized to change.
			expected.Content = message.Content
		}

		if !reflect.DeepEqual(message, expected) {

			t.Fatalf(
				"unexpected message modification: %d",
				i,
			)
		}
	}

	if compacted.ContextTokens != request.ContextTokens {
		t.Fatal("execution context changed")
	}

	if err := protocol.ValidateInferenceRequest(
		compacted,
	); err != nil {

		t.Fatal(err)
	}

	before := protocol.InferenceInputBytes(request)
	after := protocol.InferenceInputBytes(compacted)

	if after >= before {
		t.Fatal("input size was not reduced")
	}

	t.Logf("Single-turn input: %d -> %d bytes", before, after)
	t.Log("All tool identities and protected messages preserved")
}
