package protocol

type ModelMemoryCatalog struct {
	Schema      int    `json:"schema"`
	Kind        string `json:"kind"`
	Sequence    uint64 `json:"sequence"`
	Channel     string `json:"channel"`
	PublishedAt string `json:"published_at"`

	Profiles []ModelMemoryCatalogEntry `json:"profiles"`
}

type ModelMemoryCatalogEntry struct {
	ModelID      string `json:"model_id"`
	Revision     string `json:"revision"`
	Architecture string `json:"architecture"`

	Artifacts []ModelMemoryArtifact `json:"artifacts"`

	MemoryProfile ModelMemoryProfile `json:"memory_profile"`
}

type ModelMemoryArtifact struct {
	Filename string `json:"filename"`
	SHA256   string `json:"sha256"`
	Size     int64  `json:"size"`
}
