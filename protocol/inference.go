package protocol

const (
	MaxInferencePromptBytes = 4096
	MaxInferenceOutputBytes = 8192

	MinInferenceContext = 512
	MaxInferenceContext = 8192

	MaxInferenceTokens = 512
)

type InferenceRequest struct {
	Prompt string `json:"prompt"`

	ContextTokens int `json:"context_tokens"`
	MaxTokens     int `json:"max_tokens"`

	Temperature float64 `json:"temperature"`
}

type InferenceResult struct {
	ModelID   string `json:"model_id"`
	RuntimeID string `json:"runtime_id"`

	Text string `json:"text"`

	ContextTokens int `json:"context_tokens"`

	PromptTokens    int `json:"prompt_tokens"`
	GeneratedTokens int `json:"generated_tokens"`

	StartupMS    int64 `json:"startup_ms"`
	GenerationMS int64 `json:"generation_ms"`
	DurationMS   int64 `json:"duration_ms"`

	PromptTokensPerSecond float64 `json:"prompt_tokens_per_second"`
	TokensPerSecond       float64 `json:"tokens_per_second"`

	FinishReason string `json:"finish_reason"`
}
