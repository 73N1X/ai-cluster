package protocol

import "encoding/json"

const (
	MaxInferenceTools     = 64
	MaxInferenceToolCalls = 32

	MaxInferenceToolNameBytes        = 64
	MaxInferenceToolDescriptionBytes = 32 * 1024
	MaxInferenceToolSchemaBytes      = 32768
	MaxInferenceToolArgumentsBytes   = 32768
	MaxInferenceToolCallIDBytes      = 128
	MaxInferenceToolsBytes           = 128 * 1024

	MaxInferenceToolDefinitionsBytes = 256 * 1024
	MaxInferenceStructuredInputBytes = 256 * 1024

	LegacyInferenceToolDescriptionBytes = 8 * 1024
	LegacyInferenceToolDefinitionsBytes = 128 * 1024
	LegacyInferenceStructuredInputBytes = 128 * 1024
)

type InferenceTool struct {
	Type string `json:"type"`

	Function InferenceToolFunction `json:"function"`
}

type InferenceToolFunction struct {
	Name string `json:"name"`

	Description string `json:"description,omitempty"`

	Parameters json.RawMessage `json:"parameters,omitempty"`

	Strict *bool `json:"strict,omitempty"`
}

type InferenceToolCall struct {
	ID string `json:"id"`

	Type string `json:"type"`

	Function InferenceFunctionCall `json:"function"`
}

type InferenceFunctionCall struct {
	Name string `json:"name"`

	Arguments string `json:"arguments"`
}

func UsesInferenceTools(request *InferenceRequest) bool {
	if request == nil {
		return false
	}

	if len(request.Tools) != 0 ||
		request.ToolChoice != "" ||
		request.ParallelToolCalls != nil {

		return true
	}

	for _, message := range request.Messages {
		if message.Role == "tool" ||
			message.ToolCallID != "" ||
			len(message.ToolCalls) != 0 {

			return true
		}
	}

	return false
}
