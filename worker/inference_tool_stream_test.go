package main

import (
	"ai-cluster/protocol"
	"context"
	"strings"
	"testing"
)

func TestNativeToolStream(t *testing.T) {

	var received []protocol.InferenceToolCallDelta

	ctx := context.WithValue(
		context.Background(),
		inferenceToolDeltaContextKey{},
		inferenceToolDeltaSink(
			func(calls []protocol.InferenceToolCallDelta) error {
				received = append(received, calls...)
				return nil
			},
		),
	)

	frames := []string{
		`{"choices":[{"index":0,"delta":{"role":"assistant"},"finish_reason":null}]}`,

		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_001","type":"function","function":{"name":"read_file","arguments":""}}]},"finish_reason":null}]}`,

		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{\"path\":"}}]},"finish_reason":null}]}`,

		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"main.go\"}"}}]},"finish_reason":null}]}`,

		`{"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":100,"completion_tokens":20,"total_tokens":120},"timings":{"prompt_ms":10,"predicted_ms":100,"prompt_per_second":1000,"predicted_per_second":200}}`,

		`[DONE]`,
	}

	var input strings.Builder

	for _, frame := range frames {
		input.WriteString("data: ")
		input.WriteString(frame)
		input.WriteString("\n\n")
	}

	response, err := readNativeInferenceStream(
		ctx,
		strings.NewReader(input.String()),
		inferenceDeltaSink(func(content string) error {
			t.Fatal("unexpected text fragment")
			return nil
		}),
	)

	if err != nil {
		t.Fatal(err)
	}

	if len(response.Choices) != 1 {
		t.Fatal("unexpected choice count")
	}

	choice := response.Choices[0]

	if choice.FinishReason != "tool_calls" {
		t.Fatal("invalid tool finish reason")
	}

	if len(choice.Message.ToolCalls) != 1 {
		t.Fatal("missing reconstructed call")
	}

	call := choice.Message.ToolCalls[0]

	if call.ID != "call_001" ||
		call.Type != "function" ||
		call.Function.Name != "read_file" ||
		call.Function.Arguments != `{"path":"main.go"}` {

		t.Fatalf("invalid reconstructed call: %+v", call)
	}

	if len(received) != 3 {
		t.Fatalf("expected 3 tool fragments, got %d", len(received))
	}

	if response.Usage.TotalTokens != 120 {
		t.Fatal("stream usage lost")
	}

	t.Log("Native tool fragments delivered incrementally")
	t.Log("Complete tool arguments reconstructed")
	t.Log("Tool finish reason and usage preserved")
}
