package protocol

import "time"

type GPU struct {
	UUID              string `json:"uuid,omitempty"`
	DriverVersion     string `json:"driver_version,omitempty"`
	ComputeCapability string `json:"compute_capability,omitempty"`

	Name        string `json:"name"`
	Vendor      string `json:"vendor"`
	Backend     string `json:"backend"`
	VRAMTotalMB uint64 `json:"vram_total_mb"`
	VRAMFreeMB  uint64 `json:"vram_free_mb"`
}

type Node struct {
	Availability *WorkerAvailabilityReport `json:"availability,omitempty"`

	Compute *ComputeTelemetry `json:"compute,omitempty"`

	Capabilities *WorkerCapabilities `json:"capabilities,omitempty"`
	Network      *NetworkTelemetry   `json:"network,omitempty"`

	ID         string    `json:"id"`
	Hostname   string    `json:"hostname"`
	OS         string    `json:"os"`
	Arch       string    `json:"arch"`
	Version    string    `json:"version"`
	Address    string    `json:"address"`
	GPUs       []GPU     `json:"gpus"`
	Available  bool      `json:"available"`
	Registered time.Time `json:"registered"`
	LastSeen   time.Time `json:"last_seen"`
}

type ClusterStatus struct {
	Version      string `json:"version"`
	TotalNodes   int    `json:"total_nodes"`
	OnlineNodes  int    `json:"online_nodes"`
	OfflineNodes int    `json:"offline_nodes"`
	TotalGPUs    int    `json:"total_gpus"`
	VRAMTotalMB  uint64 `json:"vram_total_mb"`
	VRAMFreeMB   uint64 `json:"vram_free_mb"`
	Inference    bool   `json:"master_inference"`
}
