package main

import (
	"ai-cluster/protocol"
	"os"
	"testing"
)

func setupModelTestCatalog(t *testing.T) {
	t.Helper()

	previous := masterModelCatalog

	t.Cleanup(func() {
		masterModelCatalog = previous
	})

	masterModelCatalog = &protocol.ModelCatalog{
		Schema:   1,
		Kind:     "model_catalog",
		Channel:  "dev",
		Sequence: 1,

		Models: []protocol.ModelDistribution{
			{
				ID:                   "qwen2.5-coder-7b-instruct-q4_k_m",
				DownloadBytes:        4683073536,
				RequiredDiskBytes:    5756815360,
				RecommendedVRAMBytes: 8 * 1024 * 1024 * 1024,

				Files: []protocol.ModelArtifact{
					{
						Filename:   "qwen2.5-coder-7b-instruct-q4_k_m.gguf",
						Size:       4683073536,
						ShardIndex: 1,
						ShardCount: 1,
					},
				},
			},
		},
	}
}

func TestMasterModelCatalogReal(t *testing.T) {
	path := os.Getenv(
		"AI_CLUSTER_TEST_MODEL_CATALOG",
	)

	if path == "" {
		t.Skip("Signed model catalog not configured")
	}

	previous := masterModelCatalog

	t.Cleanup(func() {
		masterModelCatalog = previous
	})

	t.Setenv("CLUSTER_MODEL_CATALOG", path)
	t.Setenv("CLUSTER_CHANNEL", "dev")

	if err := initMasterModelCatalog(); err != nil {
		t.Fatal(err)
	}

	if masterModelCatalog.Sequence != 1 ||
		len(masterModelCatalog.Models) != 1 {
		t.Fatal("Unexpected model catalog")
	}

	model := masterModelDistribution(
		"qwen2.5-coder-7b-instruct-q4_k_m",
	)

	if model == nil ||
		model.DownloadBytes != 4683073536 ||
		len(model.Files) != 1 {
		t.Fatal("Incorrect model distribution")
	}

	if masterModelDistribution("unknown") != nil {
		t.Fatal("Unauthorized model found")
	}

	t.Log("Signed model catalog verified by Master")
	t.Log("Authorized model:", model.ID)
	t.Log("Model bytes:", model.DownloadBytes)
}
