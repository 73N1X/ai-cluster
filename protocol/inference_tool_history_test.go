package protocol

import "testing"

func TestInferenceToolHistory(t *testing.T) {

	call := InferenceToolCall{
		ID:   "call_001",
		Type: "function",
		Function: InferenceFunctionCall{
			Name:      "read_file",
			Arguments: `{"path":"main.go"}`,
		},
	}

	user := InferenceMessage{
		Role:    "user",
		Content: "Read main.go",
	}

	assistant := InferenceMessage{
		Role:      "assistant",
		ToolCalls: []InferenceToolCall{call},
	}

	tool := InferenceMessage{
		Role:       "tool",
		ToolCallID: call.ID,
		Content:    "package main",
	}

	orphan := tool
	orphan.ToolCallID = "unknown_call"

	secondCall := call
	secondCall.ID = "call_002"

	parallelAssistant := assistant
	parallelAssistant.ToolCalls = []InferenceToolCall{
		call,
		secondCall,
	}

	secondTool := tool
	secondTool.ToolCallID = secondCall.ID

	emptyTool := tool
	emptyTool.Content = ""

	tests := []struct {
		name     string
		messages []InferenceMessage
		invalid  bool
	}{
		{
			name: "valid_history",
			messages: []InferenceMessage{
				user, assistant, tool,
			},
		},
		{
			name: "valid_parallel_history",
			messages: []InferenceMessage{
				user, parallelAssistant, secondTool, tool,
			},
		},
		{
			name: "valid_empty_tool_output",
			messages: []InferenceMessage{
				user, assistant, emptyTool,
			},
		},
		{
			name: "orphan_tool_response",
			messages: []InferenceMessage{
				user, orphan,
			},
			invalid: true,
		},
		{
			name: "unmatched_tool_response",
			messages: []InferenceMessage{
				user, assistant, orphan,
			},
			invalid: true,
		},
		{
			name: "duplicate_tool_response",
			messages: []InferenceMessage{
				user, assistant, tool, tool,
			},
			invalid: true,
		},
		{
			name: "unresolved_tool_call",
			messages: []InferenceMessage{
				user, assistant,
			},
			invalid: true,
		},
		{
			name: "partially_resolved_parallel_calls",
			messages: []InferenceMessage{
				user, parallelAssistant, tool,
			},
			invalid: true,
		},
		{
			name: "interrupted_tool_sequence",
			messages: []InferenceMessage{
				user, assistant, user, tool,
			},
			invalid: true,
		},
		{
			name: "duplicate_historical_call",
			messages: []InferenceMessage{
				user, assistant, tool, assistant, tool,
			},
			invalid: true,
		},
		{
			name: "missing_user",
			messages: []InferenceMessage{
				assistant, tool,
			},
			invalid: true,
		},
		{
			name: "empty_assistant",
			messages: []InferenceMessage{
				user,
				{Role: "assistant"},
			},
			invalid: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {

			request := &InferenceRequest{
				Messages: tc.messages,
			}

			err := ValidateInferenceToolHistory(request)

			if (err != nil) != tc.invalid {
				t.Fatalf("unexpected validation result: %v", err)
			}
		})
	}
}
