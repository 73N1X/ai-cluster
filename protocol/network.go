package protocol

import "time"

type WorkerCapabilities struct {

	// Advertise only after elastic execution and
	// cleanup support have been fully implemented.
	ElasticComputeVersion int `json:"elastic_compute_version,omitempty"`

	DistributedChat bool `json:"distributed_chat,omitempty"`

	DistributedWeightedSplit bool `json:"distributed_weighted_split,omitempty"`

	ModelMemoryProfiles bool `json:"model_memory_profiles,omitempty"`

	ModelMemorySequence uint64 `json:"model_memory_sequence,omitempty"`

	ModelMemorySHA256 string `json:"model_memory_sha256,omitempty"`

	DistributedInference bool `json:"distributed_inference,omitempty"`

	LocalModelSharding bool `json:"local_model_sharding,omitempty"`

	MultiGPUExecution bool `json:"multi_gpu_execution,omitempty"`

	MultiBackendPerformance bool `json:"multi_backend_performance,omitempty"`
	ProgressivePerformance  bool `json:"progressive_performance,omitempty"`
	BenchmarkCancellation   bool `json:"benchmark_cancellation,omitempty"`
	MultiBackendInference   bool `json:"multi_backend_inference,omitempty"`

	NativeVulkanProbe bool `json:"native_vulkan_probe,omitempty"`

	MultiRuntimeRegistry bool `json:"multi_runtime_registry,omitempty"`

	GPUSelection bool `json:"gpu_selection,omitempty"`

	ToolCalling bool `json:"tool_calling,omitempty"`

	ExtendedToolInput bool `json:"extended_tool_input,omitempty"`

	ChatMessages       bool `json:"chat_messages,omitempty"`
	InferenceStreaming bool `json:"inference_streaming,omitempty"`

	InferenceExecution bool `json:"inference_execution,omitempty"`
	ModelProvision     bool `json:"model_provision,omitempty"`
	RuntimeProvision   bool `json:"runtime_provision,omitempty"`
	ProtocolVersion    int  `json:"protocol_version"`
	PrivateNetwork     bool `json:"private_network"`
	TCPBenchmark       bool `json:"tcp_benchmark"`
	RemoteBenchmark    bool `json:"remote_benchmark"`
	ComputeReady       bool `json:"compute_ready"`
}

type NetworkTelemetry struct {
	Throughput []ThroughputMeasurement `json:"throughput,omitempty"`

	Connected      bool       `json:"connected"`
	Address        string     `json:"address,omitempty"`
	BenchmarkReady bool       `json:"benchmark_ready"`
	UpdatedAt      time.Time  `json:"updated_at"`
	Peers          []PeerLink `json:"peers,omitempty"`
}

type PeerLink struct {
	NodeID     string    `json:"node_id"`
	Address    string    `json:"address"`
	LatencyMS  float64   `json:"latency_ms"`
	Route      string    `json:"route"`
	MeasuredAt time.Time `json:"measured_at"`
}

type TransferMeasurement struct {
	Bytes      int64   `json:"bytes"`
	DurationMS int64   `json:"duration_ms"`
	Mbps       float64 `json:"mbps"`
	Completed  bool    `json:"completed"`
	Error      string  `json:"error,omitempty"`
}

type ThroughputMeasurement struct {
	NodeID     string              `json:"node_id"`
	Address    string              `json:"address"`
	Upload     TransferMeasurement `json:"upload"`
	Download   TransferMeasurement `json:"download"`
	MeasuredAt time.Time           `json:"measured_at"`
}
