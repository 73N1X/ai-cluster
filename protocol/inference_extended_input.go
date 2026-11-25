package protocol

import "encoding/json"

// RequiresExtendedToolInput identifies requests that exceed
// the original tool-calling input limits.
func RequiresExtendedToolInput(
	request *InferenceRequest,
) bool {

	if request == nil || !UsesInferenceTools(request) {
		return false
	}

	for _, tool := range request.Tools {

		if len(tool.Function.Description) >
			LegacyInferenceToolDescriptionBytes {

			return true
		}
	}

	raw, err := json.Marshal(request.Tools)

	if err != nil ||
		len(raw) > LegacyInferenceToolDefinitionsBytes {

		return true
	}

	return InferenceInputBytes(request) >
		LegacyInferenceStructuredInputBytes
}
