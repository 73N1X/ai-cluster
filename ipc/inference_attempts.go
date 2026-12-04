package ipc

import "time"

type InferenceAttemptCounters struct {
	Started   uint64 `json:"started"`
	Completed uint64 `json:"completed"`
	Failed    uint64 `json:"failed"`
	Cancelled uint64 `json:"cancelled"`
	TimedOut  uint64 `json:"timed_out"`
}

type InferenceAttemptSample struct {
	ID        uint64 `json:"id"`
	ModelID   string `json:"model_id"`
	RuntimeID string `json:"runtime_id"`

	State     string `json:"state"`
	Streaming bool   `json:"streaming"`

	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`

	ElapsedMS int64 `json:"elapsed_ms"`

	// Time from native completion request initiation
	// to the first validated text or tool output.
	// This is not necessarily exact token-level TTFT.
	FirstOutputMS *int64 `json:"first_output_ms,omitempty"`

	// Available only after successful native result
	// and token-accounting validation.
	InputTokens  *uint64 `json:"input_tokens,omitempty"`
	OutputTokens *uint64 `json:"output_tokens,omitempty"`

	PrefillTokensPerSecond *float64 `json:"prefill_tokens_per_second,omitempty"`
	DecodeTokensPerSecond  *float64 `json:"decode_tokens_per_second,omitempty"`
}

type InferenceAttemptSnapshot struct {
	History *InferenceHistorySnapshot `json:"history,omitempty"`

	Scope      string    `json:"scope"`
	MeasuredAt time.Time `json:"measured_at"`

	Counters InferenceAttemptCounters `json:"counters"`

	ActiveCount int `json:"active_count"`

	Active []InferenceAttemptSample `json:"active"`
	Recent []InferenceAttemptSample `json:"recent"`

	ActiveTruncated bool `json:"active_truncated"`
}
