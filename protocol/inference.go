package protocol

const (
	MaxInferencePromptBytes = 128 * 1024
	MaxInferenceOutputBytes = 64 * 1024

	MinInferenceContext = 512
	MaxInferenceContext = 32768

	MaxInferenceTokens = 4096
)

type InferenceMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`

	ToolCallID string `json:"tool_call_id,omitempty"`

	ToolCalls []InferenceToolCall `json:"tool_calls,omitempty"`
}

type InferenceRequest struct {
	Stream bool `json:"stream,omitempty"`

	ShardGPUUUIDs []string `json:"shard_gpu_uuids,omitempty"`

	ShardPlan *InferenceShardPlan `json:"shard_plan,omitempty"`

	BenchmarkVulkanDriverUUID string `json:"benchmark_vulkan_driver_uuid,omitempty"`

	BenchmarkVulkanDriverVersion uint32 `json:"benchmark_vulkan_driver_version,omitempty"`

	RuntimeID string `json:"runtime_id,omitempty"`
	Backend   string `json:"backend,omitempty"`

	BenchmarkProfile   string `json:"benchmark_profile,omitempty"`
	BenchmarkRuntimeID string `json:"benchmark_runtime_id,omitempty"`
	BenchmarkDriverAPI int    `json:"benchmark_driver_api,omitempty"`

	GPUUUID string `json:"gpu_uuid,omitempty"`

	Prompt string `json:"prompt,omitempty"`

	Messages []InferenceMessage `json:"messages,omitempty"`

	Tools []InferenceTool `json:"tools,omitempty"`

	ToolChoice string `json:"tool_choice,omitempty"`

	ParallelToolCalls *bool `json:"parallel_tool_calls,omitempty"`

	ContextTokens int `json:"context_tokens"`
	MaxTokens     int `json:"max_tokens"`

	Temperature float64 `json:"temperature"`
}

type InferenceResult struct {
	Distributed *DistributedInferenceMeasurement `json:"distributed,omitempty"`

	ShardPlan *InferenceShardPlan `json:"shard_plan,omitempty"`

	ShardMeasurements []InferenceShardMeasurement `json:"shard_measurements,omitempty"`

	Backend string `json:"backend,omitempty"`

	VulkanAPIVersion    uint32 `json:"vulkan_api_version,omitempty"`
	VulkanDriverVersion uint32 `json:"vulkan_driver_version,omitempty"`
	VulkanDriverUUID    string `json:"vulkan_driver_uuid,omitempty"`

	VulkanModelBufferBytes   uint64 `json:"vulkan_model_buffer_bytes,omitempty"`
	VulkanKVBufferBytes      uint64 `json:"vulkan_kv_buffer_bytes,omitempty"`
	VulkanComputeBufferBytes uint64 `json:"vulkan_compute_buffer_bytes,omitempty"`

	EngineReused bool  `json:"engine_reused,omitempty"`
	EngineAgeMS  int64 `json:"engine_age_ms,omitempty"`

	CUDAKVBufferBytes      uint64 `json:"cuda_kv_buffer_bytes,omitempty"`
	CUDAComputeBufferBytes uint64 `json:"cuda_compute_buffer_bytes,omitempty"`

	CUDAModelBufferBytes uint64 `json:"cuda_model_buffer_bytes,omitempty"`

	GPUUUID string `json:"gpu_uuid,omitempty"`

	CUDADriverAPI int `json:"cuda_driver_api,omitempty"`

	VRAMTotalBytes      uint64 `json:"vram_total_bytes,omitempty"`
	VRAMFreeBeforeBytes uint64 `json:"vram_free_before_bytes,omitempty"`
	VRAMEstimatedBytes  uint64 `json:"vram_estimated_bytes,omitempty"`

	ModelCatalogSequence uint64 `json:"model_catalog_sequence,omitempty"`

	ModelID   string `json:"model_id"`
	RuntimeID string `json:"runtime_id"`

	Text string `json:"text"`

	ToolCalls []InferenceToolCall `json:"tool_calls,omitempty"`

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
