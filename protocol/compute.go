package protocol

import "time"

type ComputeTelemetry struct {
	Engines []InferenceEngineTelemetry `json:"engines,omitempty"`

	Models []InstalledModelTelemetry `json:"models,omitempty"`

	CUDAInitialized   bool         `json:"cuda_initialized"`
	CUDADriverAPI     int          `json:"cuda_driver_api,omitempty"`
	CUDADevices       []CUDADevice `json:"cuda_devices,omitempty"`
	RuntimeReady      bool         `json:"runtime_ready"`
	RuntimeVersion    string       `json:"runtime_version,omitempty"`
	RuntimeID         string       `json:"runtime_id,omitempty"`
	RuntimeMeasuredAt *time.Time   `json:"runtime_measured_at,omitempty"`

	DiskFreeBytes  uint64    `json:"disk_free_bytes"`
	DiskTotalBytes uint64    `json:"disk_total_bytes"`
	Error          string    `json:"error,omitempty"`
	MeasuredAt     time.Time `json:"measured_at"`
}

type CUDADevice struct {
	Index        int    `json:"index"`
	UUID         string `json:"uuid"`
	Name         string `json:"name"`
	ComputeMajor int    `json:"compute_major"`
	ComputeMinor int    `json:"compute_minor"`
	MemoryBytes  uint64 `json:"memory_bytes"`
}
