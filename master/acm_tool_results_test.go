package main

import (
	"ai-cluster/protocol"
	"reflect"
	"strings"
	"testing"
)

func acmToolCompactionFixture() *protocol.InferenceRequest {

	request := acmTestRequest()

	request.ContextTokens = 32768

	first := protocol.InferenceToolCall{
		ID:   "call_first",
		Type: "function",
		Function: protocol.InferenceFunctionCall{
			Name:      "read_file",
			Arguments: `{"path":"first.go"}`,
		},
	}

	second := first
	second.ID = "call_second"
	second.Function.Arguments =
		`{"path":"second.go"}`

	recent := first
	recent.ID = "call_recent"

	request.Messages = []protocol.InferenceMessage{
		{
			Role:    "system",
			Content: "Preserve original instructions.",
		},
		{
			Role:    "user",
			Content: "Analyze the source files",
		},
		{
			Role: "assistant",
			ToolCalls: []protocol.InferenceToolCall{
				first, second,
			},
		},
		{
			Role:       "tool",
			ToolCallID: second.ID,
			Content: strings.Repeat(
				"Historical second source file. ", 300,
			),
		},
		{
			Role:       "tool",
			ToolCallID: first.ID,
			Content: strings.Repeat(
				"Historical first source file. ", 500,
			),
		},
		{
			Role:    "assistant",
			Content: "Source analysis completed.",
		},
		{
			Role:    "user",
			Content: "Analyze the recent source file",
		},
		{
			Role: "assistant",
			ToolCalls: []protocol.InferenceToolCall{
				recent,
			},
		},
		{
			Role:       "tool",
			ToolCallID: recent.ID,
			Content: strings.Repeat(
				"Recent source file. ", 1000,
			),
		},
		{
			Role:    "assistant",
			Content: "Recent source reviewed.",
		},
		{
			Role:    "user",
			Content: "Continue the current task",
		},
	}

	return request
}

func TestACMToolResultSelection(t *testing.T) {

	request := acmToolCompactionFixture()

	candidates, err := selectACMToolResults(
		request, 2,
	)

	if err != nil {
		t.Fatal(err)
	}

	if len(candidates) != 2 {
		t.Fatalf(
			"expected two historical results: %+v",
			candidates,
		)
	}

	if candidates[0].ToolCallID != "call_first" ||
		candidates[1].ToolCallID != "call_second" {

		t.Fatal("incorrect tool result ranking")
	}

	for _, candidate := range candidates {

		if candidate.ToolCallID == "call_recent" {
			t.Fatal("recent result selected")
		}
	}

	t.Log("Largest historical tool results prioritized")
	t.Log("Recent tool results protected")
}

func TestACMToolResultCompaction(t *testing.T) {

	request := acmToolCompactionFixture()

	original := append(
		[]protocol.InferenceMessage(nil),
		request.Messages...,
	)

	compacted, err := applyACMToolResultSummaries(
		request,
		2,
		[]acmToolResultSummary{
			{
				Index:      4,
				ToolCallID: "call_first",
				Summary:    "First file analyzed successfully.",
			},
			{
				Index:      3,
				ToolCallID: "call_second",
				Summary:    "Second file reviewed.",
			},
		},
	)

	if err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(
		request.Messages, original,
	) {

		t.Fatal("original request mutated")
	}

	if len(compacted.Messages) != len(original) {
		t.Fatal("tool history length changed")
	}

	for i, message := range compacted.Messages {

		if i == 3 || i == 4 {

			if message.ToolCallID !=
				original[i].ToolCallID ||
				message.Role != "tool" {

				t.Fatal("tool identity modified")
			}

			continue
		}

		if !reflect.DeepEqual(message, original[i]) {
			t.Fatalf("protected message changed: %d", i)
		}
	}

	if err := protocol.ValidateInferenceToolHistory(
		compacted,
	); err != nil {

		t.Fatal(err)
	}

	t.Logf(
		"Tool history bytes: %d -> %d",
		protocol.InferenceInputBytes(request),
		protocol.InferenceInputBytes(compacted),
	)

	t.Log("Parallel calls preserved")
	t.Log("Historical identifiers preserved")
	t.Log("Original ordering preserved")
	t.Log("Recent results preserved")
}

func TestACMToolResultInvalidReplacement(t *testing.T) {

	request := acmToolCompactionFixture()

	cases := [][]acmToolResultSummary{
		{
			{
				Index:      8,
				ToolCallID: "call_recent",
				Summary:    "Unauthorized recent replacement",
			},
		},
		{
			{
				Index:      4,
				ToolCallID: "wrong_id",
				Summary:    "Invalid identity",
			},
		},
		{
			{
				Index:      4,
				ToolCallID: "call_first",
				Summary:    "",
			},
		},
		{
			{
				Index:      4,
				ToolCallID: "call_first",
				Summary:    strings.Repeat("x", 9000),
			},
		},
		{
			{
				Index:      4,
				ToolCallID: "call_first",
				Summary:    "First",
			},
			{
				Index:      4,
				ToolCallID: "call_first",
				Summary:    "Duplicate",
			},
		},
	}

	for i, summaries := range cases {

		if _, err := applyACMToolResultSummaries(
			request,
			2,
			summaries,
		); err == nil {

			t.Fatalf(
				"invalid replacement accepted: %d", i,
			)
		}
	}
}

func TestACMToolResultRejectMalformedHistory(t *testing.T) {

	request := acmToolCompactionFixture()

	request.Messages[3].ToolCallID = "unknown"

	if _, err := selectACMToolResults(
		request, 2,
	); err == nil {

		t.Fatal("malformed tool history accepted")
	}
}

func TestACMToolResultSystemProtection(t *testing.T) {

	request := acmToolCompactionFixture()

	request.Messages[5].Role = "system"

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
