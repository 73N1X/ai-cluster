package protocol

import (
	"encoding/json"
	"strings"
	"testing"
)

func extendedInputTestRequest(size int) *InferenceRequest {
	return &InferenceRequest{
		Messages: []InferenceMessage{
			{
				Role:    "user",
				Content: "Hello",
			},
		},
		Tools: []InferenceTool{
			{
				Type: "function",
				Function: InferenceToolFunction{
					Name:        "test_tool",
					Description: strings.Repeat("a", size),
					Parameters: json.RawMessage(
						`{"type":"object"}`,
					),
				},
			},
		},
		ContextTokens: 32768,
		MaxTokens:     4096,
		Temperature:   0.7,
	}
}

func TestExtendedToolDescriptionLimits(t *testing.T) {

	cases := []struct {
		name     string
		size     int
		extended bool
		invalid  bool
	}{
		{"legacy boundary", 8192, false, false},
		{"legacy boundary plus one", 8193, true, false},
		{"Kilo Code real size", 8249, true, false},
		{"extended boundary", 32768, true, false},
		{"extended boundary plus one", 32769, true, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {

			request := extendedInputTestRequest(tc.size)

			if RequiresExtendedToolInput(request) != tc.extended {
				t.Fatal("Incorrect extended capability requirement")
			}

			err := ValidateInferenceRequest(request)

			if (err != nil) != tc.invalid {
				t.Fatalf("Unexpected validation result: %v", err)
			}
		})
	}
}

func TestExtendedStructuredInput(t *testing.T) {

	request := extendedInputTestRequest(8192)

	for i := 0; i < 16; i++ {
		tool := request.Tools[0]

		tool.Function.Name = "tool_" +
			strings.Repeat("x", i+1)

		request.Tools = append(request.Tools, tool)
	}

	if InferenceInputBytes(request) <=
		LegacyInferenceStructuredInputBytes {
		t.Fatal("Test request did not exceed legacy limit")
	}

	if !RequiresExtendedToolInput(request) {
		t.Fatal("Extended capability required")
	}

	if err := ValidateInferenceRequest(request); err != nil {
		t.Fatal(err)
	}

	request.Messages[0].Content =
		strings.Repeat("a", 128*1024-1024)

	if InferenceInputBytes(request) <=
		MaxInferenceStructuredInputBytes {
		t.Fatal("Test request did not exceed extended limit")
	}

	if ValidateInferenceRequest(request) == nil {
		t.Fatal("Oversized structured input accepted")
	}
}

func TestExtendedInputPreservesOutputLimits(t *testing.T) {

	if MaxInferenceToolsBytes != 128*1024 {
		t.Fatal("Tool call output limit changed")
	}

	if MaxInferenceToolArgumentsBytes != 32768 {
		t.Fatal("Tool argument limit changed")
	}

	if MaxInferenceStreamFrameBytes != 32768 {
		t.Fatal("WebSocket frame limit changed")
	}

	if MaxInferencePromptBytes != 128*1024 {
		t.Fatal("Legacy prompt limit changed")
	}

	if MaxInferenceTokens != 4096 {
		t.Fatal("Generation limit changed")
	}

	if MaxInferenceContext != 32768 {
		t.Fatal("Context limit changed")
	}
}
