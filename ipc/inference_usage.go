package ipc

import "time"

// Validated native runtime result.
// Does not contain prompt or generated content.
type InferenceUsageSample struct {
	Sequence    uint64    `json:"sequence"`
	CompletedAt time.Time `json:"completed_at"`

	ModelID string `json:"model_id,omitempty"`

	InputTokens  uint64 `json:"input_tokens"`
	OutputTokens uint64 `json:"output_tokens"`

	PrefillTokensPerSecond float64 `json:"prefill_tokens_per_second"`
	DecodeTokensPerSecond  float64 `json:"decode_tokens_per_second"`

	GenerationMS      int64 `json:"generation_ms"`
	RuntimeDurationMS int64 `json:"runtime_duration_ms"`

	ContextTokens int `json:"context_tokens"`
}

type InferenceUsageTotals struct {
	StartedAt time.Time `json:"started_at"`

	RuntimeCompletions uint64 `json:"runtime_completions"`

	InputTokens  uint64 `json:"input_tokens"`
	OutputTokens uint64 `json:"output_tokens"`
	TotalTokens  uint64 `json:"total_tokens"`

	RuntimeDurationMS uint64 `json:"runtime_duration_ms"`
}

type InferenceUsageSnapshot struct {
    Attempts *InferenceAttemptSnapshot `json:"attempts,omitempty"`

	Lifetime          *InferenceUsageTotals `json:"lifetime,omitempty"`
	PersistenceStatus string                `json:"persistence_status,omitempty"`
	LastSavedAt       *time.Time            `json:"last_saved_at,omitempty"`

	Scope string `json:"scope"`

	StartedAt  time.Time `json:"started_at"`
	MeasuredAt time.Time `json:"measured_at"`

	RuntimeCompletions uint64 `json:"runtime_completions"`

	InputTokens  uint64 `json:"input_tokens"`
	OutputTokens uint64 `json:"output_tokens"`
	TotalTokens  uint64 `json:"total_tokens"`

	RuntimeDurationMS uint64 `json:"runtime_duration_ms"`

	Recent []InferenceUsageSample `json:"recent,omitempty"`
}
