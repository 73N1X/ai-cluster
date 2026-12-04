package protocol

import "time"

type ModelCatalog struct {
	Schema      int    `json:"schema"`
	Kind        string `json:"kind"`
	Sequence    uint64 `json:"sequence"`
	Channel     string `json:"channel"`
	PublishedAt string `json:"published_at"`

	Models []ModelDistribution `json:"models"`
}

type ModelDistribution struct {
	ID   string `json:"id"`
	Name string `json:"name"`

	Repository string `json:"repository"`
	Revision   string `json:"revision"`
	License    string `json:"license"`

	Format       string `json:"format"`
	Architecture string `json:"architecture"`
	Quantization string `json:"quantization"`

	Parameters uint64 `json:"parameters"`

	ContextTokens        int `json:"context_tokens"`
	DefaultContextTokens int `json:"default_context_tokens"`

	DownloadBytes     int64 `json:"download_bytes"`
	RequiredDiskBytes int64 `json:"required_disk_bytes"`

	RecommendedVRAMBytes uint64 `json:"recommended_vram_bytes"`

	MemoryProfile *ModelMemoryProfile `json:"-"`

	EntryFile string `json:"entry_file"`

	Files []ModelArtifact `json:"files"`
}

type ModelArtifact struct {
	Filename string `json:"filename"`
	SHA256   string `json:"sha256"`
	Size     int64  `json:"size"`

	ShardIndex int `json:"shard_index"`
	ShardCount int `json:"shard_count"`
}

type ModelProvisionResult struct {
	ModelID         string `json:"model_id"`
	CatalogSequence uint64 `json:"catalog_sequence"`

	Installed bool `json:"installed"`
	Verified  bool `json:"verified"`

	FilesVerified int   `json:"files_verified"`
	TotalBytes    int64 `json:"total_bytes"`
	DurationMS    int64 `json:"duration_ms"`
}

type InstalledModelTelemetry struct {
	ModelID         string `json:"model_id"`
	Revision        string `json:"revision"`
	CatalogSequence uint64 `json:"catalog_sequence"`

	Installed bool `json:"installed"`
	Verified  bool `json:"verified"`

	FilesVerified int   `json:"files_verified"`
	TotalBytes    int64 `json:"total_bytes"`

	MeasuredAt time.Time `json:"measured_at"`
}
