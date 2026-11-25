package protocol

import (
	"encoding/json"
	"testing"
)

func TestInferenceToolAdmission(t *testing.T) {

	request := InferenceRequest{
		Messages: []InferenceMessage{
			{
				Role:    "user",
				Content: "Read main.go",
			},
		},

		ContextTokens: 8192,
		MaxTokens:     512,
		Temperature:   0.2,

		ToolChoice: "required",

		Tools: []InferenceTool{
			{
				Type: "function",

				Function: InferenceToolFunction{
					Name: "read_file",

					Parameters: json.RawMessage(
						`{"type":"object","properties":{"path":{"type":"string"}},"required":["path"]}`,
					),
				},
			},
		},
	}

	t.Run("conventional", func(t *testing.T) {

		if err := ValidateInferenceRequest(
			&request,
		); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("streaming", func(t *testing.T) {

		streamed := request
		streamed.Stream = true

		if err := ValidateInferenceRequest(
			&streamed,
		); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("legacy_rejected", func(t *testing.T) {

		if LegacyInferenceLimits(&request) {
			t.Fatal("tool request accepted by legacy path")
		}
	})

	t.Run("benchmark_rejected", func(t *testing.T) {

		benchmark := request
		benchmark.BenchmarkProfile = "test"

		if ValidateInferenceRequest(&benchmark) == nil {
			t.Fatal("benchmark tool request accepted")
		}
	})

	t.Run("missing_required_tools", func(t *testing.T) {

		invalid := request
		invalid.Tools = nil

		if ValidateInferenceRequest(&invalid) == nil {
			t.Fatal("required tool choice without tools accepted")
		}
	})

	t.Run("historical_identity_reuse", func(t *testing.T) {

		historical := request

		call := InferenceToolCall{
			ID:   "call_001",
			Type: "function",

			Function: InferenceFunctionCall{
				Name:      "read_file",
				Arguments: `{"path":"main.go"}`,
			},
		}

		historical.Messages = append(
			append([]InferenceMessage(nil), request.Messages...),

			InferenceMessage{
				Role:      "assistant",
				ToolCalls: []InferenceToolCall{call},
			},

			InferenceMessage{
				Role:       "tool",
				ToolCallID: call.ID,
				Content:    "File contents",
			},
		)

		if ValidateInferenceOutput(
			&historical,
			"",
			[]InferenceToolCall{call},
			"tool_calls",
		) == nil {
			t.Fatal("historical tool identity reused")
		}
	})
}
