package main

import (
	"ai-cluster/internal/modelmemorycatalog"
	"ai-cluster/protocol"
	"strings"
	"testing"
)

func TestDynamicMemoryNegotiation(t *testing.T) {

	previousCatalog := masterMemoryCatalog
	previousState := masterMemoryCatalogState

	t.Cleanup(func() {
		masterMemoryCatalog = previousCatalog
		masterMemoryCatalogState = previousState
	})

	const mib = uint64(1024 * 1024)

	model := &protocol.ModelDistribution{
		ID:            "generic-model",
		Revision:      strings.Repeat("a", 40),
		Architecture:  "generic-attention",
		DownloadBytes: int64(2048 * mib),
		ContextTokens: 32768,

		Files: []protocol.ModelArtifact{
			{
				Filename:   "model.gguf",
				SHA256:     strings.Repeat("b", 64),
				Size:       int64(2048 * mib),
				ShardIndex: 1,
				ShardCount: 1,
			},
		},
	}

	profile := protocol.ModelMemoryProfile{
		Schema:           1,
		WeightsBytes:     2048 * mib,
		KVBytesPerToken:  64 * 1024,
		ContextAlignment: 256,
		CacheTypeK:       "f16",
		CacheTypeV:       "f16",
	}

	masterMemoryCatalog = &protocol.ModelMemoryCatalog{
		Sequence: 1,
		Profiles: []protocol.ModelMemoryCatalogEntry{
			{
				ModelID:      model.ID,
				Revision:     model.Revision,
				Architecture: model.Architecture,

				Artifacts: []protocol.ModelMemoryArtifact{
					{
						Filename: model.Files[0].Filename,
						SHA256:   model.Files[0].SHA256,
						Size:     model.Files[0].Size,
					},
				},

				MemoryProfile: profile,
			},
		},
	}

	masterMemoryCatalogState = modelmemorycatalog.State{
		Sequence: 1,
		SHA256:   strings.Repeat("c", 64),
	}

	synchronized := protocol.WorkerCapabilities{
		ModelMemoryProfiles: true,
		ModelMemorySequence: 1,
		ModelMemorySHA256:   masterMemoryCatalogState.SHA256,
	}

	legacy := protocol.WorkerCapabilities{}

	cases := []struct {
		name         string
		capabilities protocol.WorkerCapabilities
		allowed      bool
		expected     uint64
	}{
		{
			"synchronized",
			synchronized,
			true,
			4864 * mib,
		},
		{
			"legacy worker",
			legacy,
			true,
			6912 * mib,
		},
		{
			"wrong sequence",
			protocol.WorkerCapabilities{
				ModelMemoryProfiles: true,
				ModelMemorySequence: 2,
				ModelMemorySHA256:   masterMemoryCatalogState.SHA256,
			},
			false,
			0,
		},
		{
			"wrong digest",
			protocol.WorkerCapabilities{
				ModelMemoryProfiles: true,
				ModelMemorySequence: 1,
				ModelMemorySHA256:   strings.Repeat("d", 64),
			},
			false,
			0,
		},
		{
			"missing capability",
			protocol.WorkerCapabilities{
				ModelMemorySequence: 1,
				ModelMemorySHA256:   masterMemoryCatalogState.SHA256,
			},
			false,
			0,
		},
	}

	for _, c := range cases {

		t.Run(c.name, func(t *testing.T) {

			node := &protocol.Node{
				Capabilities: &c.capabilities,
			}

			required, err :=
				estimateWorkerInferenceMemory(
					node,
					model,
					32768,
				)

			if (err == nil) != c.allowed {

				t.Fatalf(
					"allowed=%t error=%v",
					c.allowed, err,
				)
			}

			if c.allowed && required != c.expected {

				t.Fatalf(
					"required=%d expected=%d",
					required, c.expected,
				)
			}
		})
	}

	// A model whose KV requirements exceed the
	// legacy estimate must remain conservative.

	masterMemoryCatalog.Profiles[0].
		MemoryProfile.KVBytesPerToken = 256 * 1024

	required, err := estimateWorkerInferenceMemory(
		&protocol.Node{
			Capabilities: &legacy,
		},
		model,
		32768,
	)

	if err != nil || required != 11008*mib {

		t.Fatalf(
			"unsafe legacy admission: required=%d error=%v",
			required, err,
		)
	}

	if model.MemoryProfile != nil {

		t.Fatal("original model distribution was mutated")
	}
}
