package protocol

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

func ValidateInferenceToolHistory(
	request *InferenceRequest,
) error {

	if request == nil {
		return fmt.Errorf("missing inference request")
	}

	if request.Prompt != "" ||
		len(request.Messages) == 0 {

		return fmt.Errorf("tool calling requires chat messages")
	}

	if len(request.Messages) > MaxInferenceMessages {
		return fmt.Errorf("too many inference messages")
	}

	pending := make(map[string]struct{})
	seen := make(map[string]struct{})

	hasUser := false

	for _, message := range request.Messages {

		if !utf8.ValidString(message.Content) {
			return fmt.Errorf("invalid message encoding")
		}

		if len(pending) != 0 && message.Role != "tool" {
			return fmt.Errorf("unresolved tool calls")
		}

		switch message.Role {

		case "system", "user":

			if len(message.ToolCalls) != 0 ||
				message.ToolCallID != "" ||
				strings.TrimSpace(message.Content) == "" {

				return fmt.Errorf("invalid conversation message")
			}

			if message.Role == "user" {
				hasUser = true
			}

		case "assistant":

			if message.ToolCallID != "" {
				return fmt.Errorf("unexpected assistant tool call identity")
			}

			if strings.TrimSpace(message.Content) == "" &&
				len(message.ToolCalls) == 0 {

				return fmt.Errorf("empty assistant message")
			}

			if err := ValidateInferenceToolCalls(
				message.ToolCalls,
			); err != nil {
				return err
			}

			for _, call := range message.ToolCalls {

				if _, exists := seen[call.ID]; exists {
					return fmt.Errorf("duplicate historical tool call")
				}

				seen[call.ID] = struct{}{}
				pending[call.ID] = struct{}{}
			}

		case "tool":

			if len(message.ToolCalls) != 0 ||
				!inferenceToolIDPattern.MatchString(
					message.ToolCallID,
				) {

				return fmt.Errorf("invalid tool response")
			}

			if _, exists := pending[message.ToolCallID]; !exists {
				return fmt.Errorf("unmatched tool response")
			}

			delete(pending, message.ToolCallID)

		default:
			return fmt.Errorf("unsupported inference message role")
		}
	}

	if !hasUser {
		return fmt.Errorf("conversation requires a user message")
	}

	if len(pending) != 0 {
		return fmt.Errorf("conversation contains unresolved tool calls")
	}

	raw, err := json.Marshal(request.Messages)

	if err != nil || len(raw) > MaxInferencePromptBytes {
		return fmt.Errorf("conversation exceeds input limit")
	}

	return nil
}
