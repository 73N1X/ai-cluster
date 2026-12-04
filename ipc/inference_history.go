package ipc

import "time"

// Terminal attempts only. Active and started counts
// remain available in the session tracker.
type InferenceHistoryTotals struct {
	Completed uint64 `json:"completed"`
	Failed    uint64 `json:"failed"`
	Cancelled uint64 `json:"cancelled"`
	TimedOut  uint64 `json:"timed_out"`

	InputTokens  uint64 `json:"input_tokens"`
	OutputTokens uint64 `json:"output_tokens"`
}

type InferenceHistoryWindow struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`

	Totals InferenceHistoryTotals `json:"totals"`
}

type InferenceHistorySnapshot struct {
	Scope string `json:"scope"`

	ObservedSince time.Time `json:"observed_since"`

	BucketSeconds int `json:"bucket_seconds"`

	Last24Hours InferenceHistoryWindow `json:"last_24_hours"`
	Last7Days   InferenceHistoryWindow `json:"last_7_days"`

	Lifetime InferenceHistoryTotals `json:"lifetime"`

	Persistence string `json:"persistence"`

	PendingSave bool `json:"pending_save"`

	LastSavedAt *time.Time `json:"last_saved_at,omitempty"`
}
