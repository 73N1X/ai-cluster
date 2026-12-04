package protocol

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

const MaxInferenceMessages = 256

func validateInferenceMessages(request *InferenceRequest) error {
	if request == nil {
		return fmt.Errorf("missing inference request")
	}

	if UsesInferenceTools(request) {
		return ValidateInferenceToolHistory(request)
	}

	if len(request.Messages) == 0 {
		if !utf8.ValidString(request.Prompt) ||
			strings.TrimSpace(request.Prompt) == "" ||
			len(request.Prompt) > MaxInferencePromptBytes {
			return fmt.Errorf("invalid inference prompt")
		}

		return nil
	}

	if request.Prompt != "" {
		return fmt.Errorf("prompt and messages are mutually exclusive")
	}

	if request.BenchmarkProfile != "" {
		return fmt.Errorf("benchmark requires legacy prompt")
	}

	if len(request.Messages) > MaxInferenceMessages {
		return fmt.Errorf("too many inference messages")
	}

	total := 0
	hasUser := false

	for _, message := range request.Messages {
		switch message.Role {
		case "system", "assistant":
		case "user":
			hasUser = true
		default:
			return fmt.Errorf("unsupported inference message role")
		}

		if !utf8.ValidString(message.Content) ||
			strings.TrimSpace(message.Content) == "" {
			return fmt.Errorf("invalid inference message content")
		}

		total += len(message.Content)

		if total > MaxInferencePromptBytes {
			return fmt.Errorf("inference messages exceed input limit")
		}
	}

	if !hasUser {
		return fmt.Errorf("conversation requires a user message")
	}

	return nil
}

func InferenceMessages(request *InferenceRequest) []InferenceMessage {
	if request == nil {
		return nil
	}

	if len(request.Messages) != 0 {
		return append([]InferenceMessage(nil), request.Messages...)
	}

	return []InferenceMessage{
		{
			Role:    "user",
			Content: request.Prompt,
		},
	}
}

func InferenceInputBytes(request *InferenceRequest) int {

	if UsesInferenceTools(request) {
		raw, err := json.Marshal(struct {
			Messages          []InferenceMessage `json:"messages"`
			Tools             []InferenceTool    `json:"tools"`
			ToolChoice        string             `json:"tool_choice,omitempty"`
			ParallelToolCalls *bool              `json:"parallel_tool_calls,omitempty"`
		}{
			Messages:          request.Messages,
			Tools:             request.Tools,
			ToolChoice:        request.ToolChoice,
			ParallelToolCalls: request.ParallelToolCalls,
		})

		if err != nil {
			return MaxInferenceRequestJSONBytes + 1
		}

		return len(raw)
	}

	if request == nil {
		return 0
	}

	if len(request.Messages) == 0 {
		return len(request.Prompt)
	}

	total := 0

	for _, message := range request.Messages {
		total += len(message.Content) + len(message.Role) + 16
	}

	return total
}
