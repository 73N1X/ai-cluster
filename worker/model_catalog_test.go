package main

import (
	"ai-cluster/protocol"
	"encoding/base64"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestModelCatalogReal(t *testing.T) {
	path := os.Getenv(
		"AI_CLUSTER_TEST_MODEL_CATALOG",
	)

	if path == "" {
		t.Skip("Real model catalog not configured")
	}

	data, err := os.ReadFile(path)

	if err != nil {
		t.Fatal(err)
	}

	catalog, err := verifyModelCatalog(data)

	if err != nil {
		t.Fatal(err)
	}

	model, err := findModelDistribution(
		catalog,
		"qwen2.5-coder-7b-instruct-q4_k_m",
	)

	if err != nil {
		t.Fatal(err)
	}

	if model.DownloadBytes != 4683073536 ||
		len(model.Files) != 1 ||
		catalog.Sequence != 1 {
		t.Fatal("Unexpected model metadata")
	}

	t.Log("Real model catalog signature verified")
	t.Log("Model:", model.ID)
	t.Log("Revision:", model.Revision)
	t.Log("Bytes:", model.DownloadBytes)

	var envelope map[string]string

	if err := json.Unmarshal(data, &envelope); err != nil {
		t.Fatal(err)
	}

	signature, err := base64.StdEncoding.
		DecodeString(envelope["signature"])

	if err != nil {
		t.Fatal(err)
	}

	signature[0] ^= 1

	envelope["signature"] = base64.StdEncoding.
		EncodeToString(signature)

	tampered, err := json.Marshal(envelope)

	if err != nil {
		t.Fatal(err)
	}

	if _, err := verifyModelCatalog(tampered); err == nil {
		t.Fatal("Tampered signature accepted")
	}

	t.Log("Tampered model catalog rejected")
}

func validTestModel() protocol.ModelDistribution {
	return protocol.ModelDistribution{
		ID:   "test-model",
		Name: "Test Model",

		Repository: "Qwen/Test",
		Revision:   strings.Repeat("a", 40),
		License:    "apache-2.0",

		Format:       "gguf",
		Architecture: "qwen2",
		Quantization: "Q4_K_M",

		Parameters: 7600000000,

		ContextTokens:        32768,
		DefaultContextTokens: 8192,

		DownloadBytes:        100,
		RequiredDiskBytes:    200,
		RecommendedVRAMBytes: 8 * 1024 * 1024 * 1024,

		EntryFile: "model.gguf",

		Files: []protocol.ModelArtifact{
			{
				Filename:   "model.gguf",
				SHA256:     strings.Repeat("a", 64),
				Size:       100,
				ShardIndex: 1,
				ShardCount: 1,
			},
		},
	}
}

func TestModelDistributionValidation(t *testing.T) {
	if err := validateModelDistribution(
		validTestModel(),
	); err != nil {
		t.Fatal(err)
	}

	cases := map[string]func(*protocol.ModelDistribution){
		"path traversal": func(m *protocol.ModelDistribution) {
			m.Files[0].Filename = "../model.gguf"
		},
		"mutable revision": func(m *protocol.ModelDistribution) {
			m.Revision = "main"
		},
		"arbitrary URL": func(m *protocol.ModelDistribution) {
			m.Repository = "https://example.com/model"
		},
		"wrong size": func(m *protocol.ModelDistribution) {
			m.DownloadBytes = 101
		},
		"invalid hash": func(m *protocol.ModelDistribution) {
			m.Files[0].SHA256 = "invalid"
		},
		"wrong entry": func(m *protocol.ModelDistribution) {
			m.EntryFile = "other.gguf"
		},
		"reserved filename": func(m *protocol.ModelDistribution) {
			m.Files[0].Filename = "CON.gguf"
		},
		"wrong context": func(m *protocol.ModelDistribution) {
			m.DefaultContextTokens = 65536
		},
		"wrong shard count": func(m *protocol.ModelDistribution) {
			m.Files[0].ShardCount = 2
		},
	}

	for name, modify := range cases {
		t.Run(name, func(t *testing.T) {
			model := validTestModel()

			modify(&model)

			if validateModelDistribution(model) == nil {
				t.Fatal("Invalid model distribution accepted")
			}
		})
	}
}

func TestModelMultipartValidation(t *testing.T) {
	model := validTestModel()

	model.DownloadBytes = 200
	model.RequiredDiskBytes = 300

	model.EntryFile = "model-00001-of-00002.gguf"

	model.Files = []protocol.ModelArtifact{
		{
			Filename:   model.EntryFile,
			SHA256:     strings.Repeat("a", 64),
			Size:       100,
			ShardIndex: 1,
			ShardCount: 2,
		},
		{
			Filename:   "model-00002-of-00002.gguf",
			SHA256:     strings.Repeat("b", 64),
			Size:       100,
			ShardIndex: 2,
			ShardCount: 2,
		},
	}

	if err := validateModelDistribution(model); err != nil {
		t.Fatal(err)
	}

	model.Files[1].Filename =
		"different-00002-of-00002.gguf"

	if validateModelDistribution(model) == nil {
		t.Fatal("Mismatched shard prefix accepted")
	}

	t.Log("Multipart model inventory validated")
}
