package protocol

import "testing"

func TestInferenceOutputValidation(t *testing.T) {

	request := &InferenceRequest{
		Tools: []InferenceTool{
			{
				Type: "function",
				Function: InferenceToolFunction{
					Name: "read_file",
				},
			},
		},
	}

	call := InferenceToolCall{
		ID:   "call_001",
		Type: "function",
		Function: InferenceFunctionCall{
			Name:      "read_file",
			Arguments: `{"path":"main.go"}`,
		},
	}

	calls := []InferenceToolCall{call}

	tests := []struct {
		name    string
		text    string
		calls   []InferenceToolCall
		finish  string
		invalid bool
	}{
		{
			name:   "normal_text",
			text:   "Hello",
			finish: "stop",
		},
		{
			name:   "token_limit",
			text:   "Hello",
			finish: "length",
		},
		{
			name:   "tool_only",
			calls:  calls,
			finish: "tool_calls",
		},
		{
			name:   "text_and_tool",
			text:   "Reading the requested file",
			calls:  calls,
			finish: "tool_calls",
		},
		{
			name:    "empty_output",
			finish:  "stop",
			invalid: true,
		},
		{
			name:    "missing_tool_calls",
			text:    "Hello",
			finish:  "tool_calls",
			invalid: true,
		},
		{
			name:    "incorrect_stop_reason",
			calls:   calls,
			finish:  "stop",
			invalid: true,
		},
		{
			name:    "truncated_tool_call",
			calls:   calls,
			finish:  "length",
			invalid: true,
		},
		{
			name:    "unknown_finish_reason",
			text:    "Hello",
			finish:  "unknown",
			invalid: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {

			err := ValidateInferenceOutput(
				request,
				tc.text,
				tc.calls,
				tc.finish,
			)

			if (err != nil) != tc.invalid {
				t.Fatalf("unexpected validation result: %v", err)
			}
		})
	}

	legacy := &InferenceRequest{}

	if ValidateInferenceOutput(
		legacy,
		"",
		calls,
		"tool_calls",
	) == nil {
		t.Fatal("unexpected tool call accepted")
	}
}
