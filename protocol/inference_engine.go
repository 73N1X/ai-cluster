package protocol

import "time"

type InferenceEngineState string

const (
	InferenceEngineLoading InferenceEngineState = "loading"
	InferenceEngineBusy    InferenceEngineState = "busy"
	InferenceEngineIdle    InferenceEngineState = "idle"
	InferenceEngineClosing InferenceEngineState = "closing"
	InferenceEngineFailed  InferenceEngineState = "failed"
)

type InferenceEngineTelemetry struct {
	State InferenceEngineState `json:"state"`

	Backend string `json:"backend"`

	GPUUUID   string `json:"gpu_uuid"`
	RuntimeID string `json:"runtime_id"`
	ModelID   string `json:"model_id"`

	CatalogSequence uint64 `json:"catalog_sequence"`

	ContextTokens int `json:"context_tokens"`

	PID uint32 `json:"pid,omitempty"`

	ModelBufferBytes   uint64 `json:"model_buffer_bytes,omitempty"`
	KVBufferBytes      uint64 `json:"kv_buffer_bytes,omitempty"`
	ComputeBufferBytes uint64 `json:"compute_buffer_bytes,omitempty"`

	CompletedRequests uint64 `json:"completed_requests"`
	ReusedRequests    uint64 `json:"reused_requests"`

	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	UpdatedAt  time.Time  `json:"updated_at"`
}
