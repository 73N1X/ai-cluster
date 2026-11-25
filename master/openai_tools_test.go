package main

import (
	"ai-cluster/protocol"
	"encoding/json"
	"strings"
	"testing"
)

func TestOpenAIToolResponse(t *testing.T) {

	result := &protocol.InferenceResult{
		FinishReason: "tool_calls",

		ToolCalls: []protocol.InferenceToolCall{
			{
				ID:   "call_001",
				Type: "function",

				Function: protocol.InferenceFunctionCall{
					Name:      "read_file",
					Arguments: `{"path":"main.go"}`,
				},
			},
		},
	}

	message := openAIInferenceMessage(result)

	if message["role"] != "assistant" {
		t.Fatal("invalid assistant role")
	}

	if message["content"] != nil {
		t.Fatal("tool-only content must be null")
	}

	raw, err := json.Marshal(message)

	if err != nil {
		t.Fatal(err)
	}

	var decoded protocol.InferenceMessage

	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}

	if len(decoded.ToolCalls) != 1 ||
		decoded.ToolCalls[0] != result.ToolCalls[0] {

		t.Fatal("tool call serialization mismatch")
	}

	result.Text = "Reading file"

	message = openAIInferenceMessage(result)

	if message["content"] != result.Text {
		t.Fatal("assistant content lost")
	}

	result.ToolCalls = nil
	result.FinishReason = "stop"

	message = openAIInferenceMessage(result)

	if _, exists := message["tool_calls"]; exists {
		t.Fatal("unexpected tool calls in text response")
	}
}

func TestOpenAIToolContextAccounting(t *testing.T) {

	request := &protocol.InferenceRequest{
		Messages: []protocol.InferenceMessage{
			{
				Role:    "user",
				Content: "Read main.go",
			},
		},

		MaxTokens: 1024,
	}

	baseline := openAIContextLimitForRequest(request)

	request.Tools = []protocol.InferenceTool{
		{
			Type: "function",

			Function: protocol.InferenceToolFunction{
				Name: "read_file",

				Description: strings.Repeat("x", 8000),

				Parameters: json.RawMessage(
					`{"type":"object"}`,
				),
			},
		},
	}

	extended := openAIContextLimitForRequest(request)

	if baseline != 4096 {
		t.Fatalf("unexpected baseline: %d", baseline)
	}

	if extended <= baseline {
		t.Fatal("tool definitions excluded from context")
	}

	if extended > protocol.MaxInferenceContext {
		t.Fatal("context exceeds protocol limit")
	}

	t.Logf(
		"Context without tools: %d, with tools: %d",
		baseline, extended,
	)
}
