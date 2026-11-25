package protocol

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

func ValidateInferenceOutput(
	request *InferenceRequest,
	text string,
	calls []InferenceToolCall,
	finishReason string,
) error {

	if request == nil {
		return fmt.Errorf("missing inference request")
	}

	if !utf8.ValidString(text) ||
		len(text) > MaxInferenceOutputBytes {

		return fmt.Errorf("invalid inference output")
	}

	if strings.TrimSpace(text) == "" &&
		len(calls) == 0 {

		return fmt.Errorf("empty inference output")
	}

	if err := ValidateGeneratedToolCalls(
		request, calls,
	); err != nil {
		return err
	}

	for _, call := range calls {
		for _, message := range request.Messages {
			for _, previous := range message.ToolCalls {
				if call.ID == previous.ID {
					return fmt.Errorf(
						"historical tool identity reused",
					)
				}
			}
		}
	}

	switch finishReason {

	case "stop", "length":

		if len(calls) != 0 {
			return fmt.Errorf("unexpected tool call finish reason")
		}

	case "tool_calls":

		if len(calls) == 0 {
			return fmt.Errorf("tool call finish reason without calls")
		}

	default:
		return fmt.Errorf("invalid inference finish reason")
	}

	return nil
}
