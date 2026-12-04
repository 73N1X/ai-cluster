package protocol

const (
	MaxInferenceRequestJSONBytes = 1024 * 1024
	MaxInferenceResultJSONBytes  = 512 * 1024
	MaxInferenceJobJSONBytes     = 2 * 1024 * 1024

	LegacyInferencePromptBytes = 4096
	LegacyInferenceOutputBytes = 8192
	LegacyInferenceContext     = 8192
	LegacyInferenceTokens      = 512
)

func LegacyInferenceLimits(request *InferenceRequest) bool {
	if UsesInferenceTools(request) {
		return false
	}

	return request != nil &&
		!request.Stream &&
		len(request.Messages) == 0 &&
		len(request.Prompt) <= LegacyInferencePromptBytes &&
		request.ContextTokens <= LegacyInferenceContext &&
		request.MaxTokens <= LegacyInferenceTokens
}
