package protocol

import "time"

type ComputeTelemetry struct {
	ModelRecoveryPending   bool `json:"model_recovery_pending,omitempty"`
	RuntimeRecoveryPending bool `json:"runtime_recovery_pending,omitempty"`

	PhysicalGPUMatches []VulkanPhysicalMatch `json:"physical_gpu_matches,omitempty"`

	Runtimes []InstalledRuntimeTelemetry `json:"runtimes,omitempty"`

	Vulkan *VulkanTelemetry `json:"vulkan,omitempty"`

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
	LUID      string `json:"luid,omitempty"`
	LUIDValid bool   `json:"luid_valid,omitempty"`
	NodeMask  uint32 `json:"node_mask,omitempty"`

	PCIBusID string `json:"pci_bus_id,omitempty"`

	Index        int    `json:"index"`
	UUID         string `json:"uuid"`
	Name         string `json:"name"`
	ComputeMajor int    `json:"compute_major"`
	ComputeMinor int    `json:"compute_minor"`
	MemoryBytes  uint64 `json:"memory_bytes"`
}
