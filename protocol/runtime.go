package protocol

type RuntimeCatalog struct {
	Schema      int                   `json:"schema"`
	Kind        string                `json:"kind"`
	Sequence    uint64                `json:"sequence"`
	Channel     string                `json:"channel"`
	PublishedAt string                `json:"published_at"`
	Runtimes    []RuntimeDistribution `json:"runtimes"`
}

type RuntimeDistribution struct {
	MinVulkanAPIVersion uint32 `json:"min_vulkan_api_version,omitempty"`

	ID      string `json:"id"`
	Engine  string `json:"engine"`
	Version string `json:"version"`
	OS      string `json:"os"`
	Arch    string `json:"arch"`
	Backend string `json:"backend"`

	CUDAToolkit      int `json:"cuda_toolkit"`
	MinCUDADriverAPI int `json:"min_cuda_driver_api"`
	MinComputeMajor  int `json:"min_compute_major"`

	DownloadBytes     int64 `json:"download_bytes"`
	InstalledBytes    int64 `json:"installed_bytes"`
	RequiredDiskBytes int64 `json:"required_disk_bytes"`

	Packages    []RuntimePackage  `json:"packages"`
	Executables map[string]string `json:"executables"`
}

type RuntimePackage struct {
	Filename       string        `json:"filename"`
	SHA256         string        `json:"sha256"`
	Size           int64         `json:"size"`
	ExtractedBytes int64         `json:"extracted_bytes"`
	Files          []RuntimeFile `json:"files"`
}

type RuntimeFile struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

type RuntimeProvisionResult struct {
	RuntimeID       string   `json:"runtime_id"`
	CatalogSequence uint64   `json:"catalog_sequence"`
	Installed       bool     `json:"installed"`
	Ready           bool     `json:"ready"`
	Devices         []string `json:"devices,omitempty"`
	DurationMS      int64    `json:"duration_ms"`
}
