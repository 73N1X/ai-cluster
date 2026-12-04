package main

import (
	"ai-cluster/protocol"
	"testing"
)

func TestOpenAIToolStreamIntegrity(t *testing.T) {

	request := &protocol.InferenceRequest{
		Tools: []protocol.InferenceTool{
			{
				Type: "function",
				Function: protocol.InferenceToolFunction{
					Name: "read_file",
				},
			},
		},
	}

	start := protocol.InferenceToolCallDelta{
		Index: 0,
		ID:    "call_001",
		Type:  "function",
		Function: protocol.InferenceFunctionCallDelta{
			Name: "read_file",
		},
	}

	fragments := []protocol.InferenceToolCallDelta{
		start,
		{
			Index: 0,
			Function: protocol.InferenceFunctionCallDelta{
				Arguments: `{"path":`,
			},
		},
		{
			Index: 0,
			Function: protocol.InferenceFunctionCallDelta{
				Arguments: `"main.go"}`,
			},
		},
	}

	t.Run("valid_integrity", func(t *testing.T) {

		stream := &openAIToolStream{
			request: request,
		}

		for _, fragment := range fragments {
			if err := stream.accept(fragment); err != nil {
				t.Fatal(err)
			}
		}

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

		if err := stream.verify(result); err != nil {
			t.Fatal(err)
		}

		result.ToolCalls[0].Function.Arguments =
			`{"path":"different.go"}`

		if stream.verify(result) == nil {
			t.Fatal("modified final arguments accepted")
		}
	})

	t.Run("unregistered_tool", func(t *testing.T) {

		stream := &openAIToolStream{
			request: request,
		}

		invalid := start
		invalid.Function.Name = "unknown_function"

		if stream.accept(invalid) == nil {
			t.Fatal("unregistered tool accepted")
		}
	})

	t.Run("arguments_before_identity", func(t *testing.T) {

		stream := &openAIToolStream{
			request: request,
		}

		if stream.accept(fragments[1]) == nil {
			t.Fatal("unidentified tool arguments accepted")
		}
	})

	t.Run("duplicate_metadata", func(t *testing.T) {

		stream := &openAIToolStream{
			request: request,
		}

		if err := stream.accept(start); err != nil {
			t.Fatal(err)
		}

		if stream.accept(start) == nil {
			t.Fatal("duplicate tool metadata accepted")
		}
	})

	t.Run("tools_disabled", func(t *testing.T) {

		disabled := *request
		disabled.ToolChoice = "none"

		stream := &openAIToolStream{
			request: &disabled,
		}

		if stream.accept(start) == nil {
			t.Fatal("disabled tool accepted")
		}
	})

	t.Run("parallel_disabled", func(t *testing.T) {

		disabled := *request
		parallel := false

		disabled.ParallelToolCalls = &parallel

		stream := &openAIToolStream{
			request: &disabled,
		}

		if err := stream.accept(start); err != nil {
			t.Fatal(err)
		}

		second := start
		second.Index = 1
		second.ID = "call_002"

		if stream.accept(second) == nil {
			t.Fatal("parallel tool accepted")
		}
	})

	t.Run("historical_identity_reuse", func(t *testing.T) {

		historical := *request

		historical.Messages = []protocol.InferenceMessage{
			{
				Role: "assistant",

				ToolCalls: []protocol.InferenceToolCall{
					{
						ID:   start.ID,
						Type: "function",

						Function: protocol.InferenceFunctionCall{
							Name:      "read_file",
							Arguments: `{}`,
						},
					},
				},
			},
		}

		stream := &openAIToolStream{
			request: &historical,
		}

		if stream.accept(start) == nil {
			t.Fatal("historical identity reuse accepted")
		}
	})

	t.Run("legacy_text", func(t *testing.T) {

		stream := &openAIToolStream{
			request: &protocol.InferenceRequest{},
		}

		if err := stream.verify(
			&protocol.InferenceResult{
				Text:         "Hello",
				FinishReason: "stop",
			},
		); err != nil {
			t.Fatal(err)
		}
	})
}
