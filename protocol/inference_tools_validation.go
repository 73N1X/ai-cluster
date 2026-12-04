package protocol

import (
	"encoding/json"
	"fmt"
	"regexp"
	"unicode/utf8"
)

var inferenceToolNamePattern = regexp.MustCompile(
	`^[a-zA-Z0-9_-]{1,64}$`,
)

var inferenceToolIDPattern = regexp.MustCompile(
	`^[a-zA-Z0-9_-]{1,128}$`,
)

func validInferenceJSONObject(raw []byte) bool {
	if !utf8.Valid(raw) {
		return false
	}

	var object map[string]json.RawMessage

	if err := json.Unmarshal(raw, &object); err != nil {
		return false
	}

	return object != nil
}

func ValidateInferenceTools(
	request *InferenceRequest,
) error {

	if request == nil {
		return fmt.Errorf("missing inference request")
	}

	if len(request.Tools) > MaxInferenceTools {
		return fmt.Errorf("too many inference tools")
	}

	switch request.ToolChoice {
	case "", "auto", "none", "required":
	default:
		return fmt.Errorf("unsupported tool choice")
	}

	if request.ToolChoice == "required" &&
		len(request.Tools) == 0 {
		return fmt.Errorf("required tool choice needs tools")
	}

	names := make(map[string]struct{}, len(request.Tools))

	for _, tool := range request.Tools {

		if tool.Type != "function" {
			return fmt.Errorf("unsupported inference tool type")
		}

		function := tool.Function

		if !inferenceToolNamePattern.MatchString(function.Name) {
			return fmt.Errorf("invalid inference tool name")
		}

		if _, exists := names[function.Name]; exists {
			return fmt.Errorf("duplicate inference tool name")
		}

		names[function.Name] = struct{}{}

		if !utf8.ValidString(function.Description) ||
			len(function.Description) > MaxInferenceToolDescriptionBytes {

			return fmt.Errorf("invalid tool description")
		}

		if function.Strict != nil && *function.Strict {
			return fmt.Errorf("strict tool schemas are not supported")
		}

		if len(function.Parameters) != 0 {
			if len(function.Parameters) > MaxInferenceToolSchemaBytes ||
				!validInferenceJSONObject(function.Parameters) {

				return fmt.Errorf("invalid tool parameters schema")
			}
		}
	}

	raw, err := json.Marshal(request.Tools)

	if err != nil || len(raw) > MaxInferenceToolDefinitionsBytes {
		return fmt.Errorf("tool definitions exceed size limit")
	}

	return nil
}

func ValidateInferenceToolCalls(
	calls []InferenceToolCall,
) error {

	if len(calls) > MaxInferenceToolCalls {
		return fmt.Errorf("too many inference tool calls")
	}

	identities := make(map[string]struct{}, len(calls))

	for _, call := range calls {

		if call.Type != "function" {
			return fmt.Errorf("invalid tool call type")
		}

		if !inferenceToolIDPattern.MatchString(call.ID) {
			return fmt.Errorf("invalid tool call identity")
		}

		if _, exists := identities[call.ID]; exists {
			return fmt.Errorf("duplicate tool call identity")
		}

		identities[call.ID] = struct{}{}

		if !inferenceToolNamePattern.MatchString(call.Function.Name) {
			return fmt.Errorf("invalid tool call function")
		}

		arguments := call.Function.Arguments

		if len(arguments) > MaxInferenceToolArgumentsBytes ||
			!validInferenceJSONObject([]byte(arguments)) {

			return fmt.Errorf("invalid tool call arguments")
		}
	}

	raw, err := json.Marshal(calls)

	if err != nil || len(raw) > MaxInferenceToolsBytes {
		return fmt.Errorf("tool calls exceed size limit")
	}

	return nil
}

func ValidateGeneratedToolCalls(
	request *InferenceRequest,
	calls []InferenceToolCall,
) error {

	if request == nil {
		return fmt.Errorf("missing inference request")
	}

	if err := ValidateInferenceToolCalls(calls); err != nil {
		return err
	}

	if len(calls) == 0 {
		if request.ToolChoice == "required" {
			return fmt.Errorf("required tool call missing")
		}

		return nil
	}

	if request.ToolChoice == "none" || len(request.Tools) == 0 {
		return fmt.Errorf("unexpected generated tool calls")
	}

	if request.ParallelToolCalls != nil &&
		!*request.ParallelToolCalls &&
		len(calls) > 1 {

		return fmt.Errorf("parallel tool calls disabled")
	}

	names := make(map[string]struct{}, len(request.Tools))

	for _, tool := range request.Tools {
		names[tool.Function.Name] = struct{}{}
	}

	for _, call := range calls {
		if _, exists := names[call.Function.Name]; !exists {
			return fmt.Errorf("generated tool is not registered")
		}
	}

	return nil
}
