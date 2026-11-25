package protocol

import (
	"encoding/json"
	"testing"
)

func TestInferenceToolValidation(t *testing.T) {

	validTool := InferenceTool{
		Type: "function",
		Function: InferenceToolFunction{
			Name: "read_file",
			Parameters: json.RawMessage(
				`{"type":"object","properties":{"path":{"type":"string"}}}`,
			),
		},
	}

	strict := true

	tests := []struct {
		name    string
		modify  func(*InferenceRequest)
		invalid bool
	}{
		{
			name: "valid",
		},
		{
			name: "required",
			modify: func(r *InferenceRequest) {
				r.ToolChoice = "required"
			},
		},
		{
			name:    "invalid_name",
			invalid: true,
			modify: func(r *InferenceRequest) {
				r.Tools[0].Function.Name = "invalid name"
			},
		},
		{
			name:    "duplicate_tool",
			invalid: true,
			modify: func(r *InferenceRequest) {
				r.Tools = append(r.Tools, r.Tools[0])
			},
		},
		{
			name:    "invalid_schema",
			invalid: true,
			modify: func(r *InferenceRequest) {
				r.Tools[0].Function.Parameters = json.RawMessage(`[]`)
			},
		},
		{
			name:    "unsupported_choice",
			invalid: true,
			modify: func(r *InferenceRequest) {
				r.ToolChoice = "invalid"
			},
		},
		{
			name:    "required_without_tools",
			invalid: true,
			modify: func(r *InferenceRequest) {
				r.ToolChoice = "required"
				r.Tools = nil
			},
		},
		{
			name:    "unsupported_strict",
			invalid: true,
			modify: func(r *InferenceRequest) {
				r.Tools[0].Function.Strict = &strict
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {

			request := &InferenceRequest{
				Tools: []InferenceTool{validTool},
			}

			if tc.modify != nil {
				tc.modify(request)
			}

			err := ValidateInferenceTools(request)

			if (err != nil) != tc.invalid {
				t.Fatalf("unexpected validation result: %v", err)
			}
		})
	}
}

func TestGeneratedToolCallValidation(t *testing.T) {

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

	validCall := InferenceToolCall{
		ID:   "call_001",
		Type: "function",
		Function: InferenceFunctionCall{
			Name:      "read_file",
			Arguments: `{"path":"main.go"}`,
		},
	}

	if err := ValidateGeneratedToolCalls(
		request,
		[]InferenceToolCall{validCall},
	); err != nil {
		t.Fatal(err)
	}

	invalidCall := validCall
	invalidCall.Function.Name = "unknown_function"

	if ValidateGeneratedToolCalls(
		request,
		[]InferenceToolCall{invalidCall},
	) == nil {
		t.Fatal("unknown tool accepted")
	}

	invalidCall = validCall
	invalidCall.Function.Arguments = `{"path":`

	if ValidateGeneratedToolCalls(
		request,
		[]InferenceToolCall{invalidCall},
	) == nil {
		t.Fatal("malformed arguments accepted")
	}

	if ValidateGeneratedToolCalls(
		request,
		[]InferenceToolCall{validCall, validCall},
	) == nil {
		t.Fatal("duplicate call identity accepted")
	}

	request.ToolChoice = "none"

	if ValidateGeneratedToolCalls(
		request,
		[]InferenceToolCall{validCall},
	) == nil {
		t.Fatal("disabled tool call accepted")
	}

	request.ToolChoice = "required"

	if ValidateGeneratedToolCalls(request, nil) == nil {
		t.Fatal("missing required call accepted")
	}

	parallel := false

	request.ToolChoice = "auto"
	request.ParallelToolCalls = &parallel

	secondCall := validCall
	secondCall.ID = "call_002"

	if ValidateGeneratedToolCalls(
		request,
		[]InferenceToolCall{validCall, secondCall},
	) == nil {
		t.Fatal("disabled parallel calls accepted")
	}
}
