package modelmemorycatalog

import (
	"ai-cluster/protocol"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func fixtures() (
	*protocol.ModelCatalog,
	*protocol.ModelMemoryCatalog,
) {

	model := protocol.ModelDistribution{
		ID:            "arbitrary-model",
		Revision:      strings.Repeat("a", 40),
		Architecture:  "test-attention",
		DownloadBytes: 2048 * 1024 * 1024,
		ContextTokens: 32768,

		Files: []protocol.ModelArtifact{
			{
				Filename:   "model.gguf",
				SHA256:     strings.Repeat("b", 64),
				Size:       2048 * 1024 * 1024,
				ShardIndex: 1,
				ShardCount: 1,
			},
		},
	}

	models := &protocol.ModelCatalog{
		Schema:   1,
		Channel:  "dev",
		Sequence: 2,
		Models:   []protocol.ModelDistribution{model},
	}

	catalog := &protocol.ModelMemoryCatalog{
		Schema:   1,
		Kind:     "model_memory_catalog",
		Channel:  "dev",
		Sequence: 1,

		PublishedAt: time.Now().UTC().
			Format(time.RFC3339Nano),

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

				MemoryProfile: protocol.ModelMemoryProfile{
					Schema:           1,
					WeightsBytes:     uint64(model.DownloadBytes),
					KVBytesPerToken:  65536,
					ContextAlignment: 256,
					CacheTypeK:       "f16",
					CacheTypeV:       "f16",
				},
			},
		},
	}

	return models, catalog
}

func signedEnvelope(
	t *testing.T,
	catalog *protocol.ModelMemoryCatalog,
	key ed25519.PrivateKey,
	domain string,
) []byte {

	t.Helper()

	payload, err := json.Marshal(catalog)

	if err != nil {
		t.Fatal(err)
	}

	signature := ed25519.Sign(
		key,
		append([]byte(domain), payload...),
	)

	data, err := json.Marshal(map[string]string{
		"payload":   base64.StdEncoding.EncodeToString(payload),
		"signature": base64.StdEncoding.EncodeToString(signature),
	})

	if err != nil {
		t.Fatal(err)
	}

	return data
}

func TestSignedMemoryCatalog(t *testing.T) {

	models, catalog := fixtures()

	public, private, err := ed25519.GenerateKey(nil)

	if err != nil {
		t.Fatal(err)
	}

	raw := signedEnvelope(
		t, catalog, private, signatureDomain,
	)

	verified, err := Verify(
		raw, public, "dev", models,
	)

	if err != nil {
		t.Fatal(err)
	}

	model, found, err := ApplyProfile(
		verified, &models.Models[0],
	)

	if err != nil ||
		!found ||
		model.MemoryProfile == nil {

		t.Fatalf("profile application failed: %v", err)
	}

	if models.Models[0].MemoryProfile != nil {

		t.Fatal("original model catalog mutated")
	}

	model.MemoryProfile.KVBytesPerToken = 1

	if verified.Profiles[0].
		MemoryProfile.KVBytesPerToken != 65536 {

		t.Fatal("verified profile mutated through result")
	}
}

func TestMemoryCatalogWrongSignatureDomain(t *testing.T) {

	models, catalog := fixtures()

	public, private, err := ed25519.GenerateKey(nil)

	if err != nil {
		t.Fatal(err)
	}

	raw := signedEnvelope(
		t, catalog, private,
		"AICluster/ModelCatalog/v1\x00",
	)

	if _, err := Verify(
		raw, public, "dev", models,
	); err == nil {

		t.Fatal("cross-domain signature accepted")
	}
}

func TestMemoryCatalogIdentityValidation(t *testing.T) {

	mutations := []struct {
		name  string
		apply func(*protocol.ModelMemoryCatalog)
	}{
		{
			"revision",
			func(c *protocol.ModelMemoryCatalog) {
				c.Profiles[0].Revision = "different"
			},
		},
		{
			"architecture",
			func(c *protocol.ModelMemoryCatalog) {
				c.Profiles[0].Architecture = "different"
			},
		},
		{
			"hash",
			func(c *protocol.ModelMemoryCatalog) {
				c.Profiles[0].Artifacts[0].SHA256 =
					strings.Repeat("c", 64)
			},
		},
		{
			"artifact size",
			func(c *protocol.ModelMemoryCatalog) {
				c.Profiles[0].Artifacts[0].Size++
			},
		},
		{
			"duplicate",
			func(c *protocol.ModelMemoryCatalog) {
				c.Profiles = append(
					c.Profiles, c.Profiles[0],
				)
			},
		},
		{
			"invalid geometry",
			func(c *protocol.ModelMemoryCatalog) {
				c.Profiles[0].MemoryProfile.KVBytesPerToken = 0
			},
		},
		{
			"unknown model",
			func(c *protocol.ModelMemoryCatalog) {
				c.Profiles[0].ModelID = "unknown"
			},
		},
		{
			"wrong channel",
			func(c *protocol.ModelMemoryCatalog) {
				c.Channel = "stable"
			},
		},
	}

	for _, mutation := range mutations {

		t.Run(mutation.name, func(t *testing.T) {

			models, catalog := fixtures()

			mutation.apply(catalog)

			if err := ValidateCatalog(
				catalog, "dev", models,
			); err == nil {

				t.Fatal("invalid catalog accepted")
			}
		})
	}
}

func TestMemoryCatalogLegacyFallback(t *testing.T) {

	models, _ := fixtures()

	model, found, err := ApplyProfile(
		nil, &models.Models[0],
	)

	if err != nil ||
		found ||
		model.MemoryProfile != nil {

		t.Fatal("legacy fallback failed")
	}
}

func TestMemoryCatalogTamperedPayload(t *testing.T) {

	models, catalog := fixtures()

	public, private, err := ed25519.GenerateKey(nil)

	if err != nil {
		t.Fatal(err)
	}

	raw := signedEnvelope(
		t, catalog, private, signatureDomain,
	)

	var envelope map[string]string

	if err := json.Unmarshal(raw, &envelope); err != nil {
		t.Fatal(err)
	}

	catalog.Profiles[0].
		MemoryProfile.KVBytesPerToken++

	payload, err := json.Marshal(catalog)

	if err != nil {
		t.Fatal(err)
	}

	envelope["payload"] =
		base64.StdEncoding.EncodeToString(payload)

	raw, err = json.Marshal(envelope)

	if err != nil {
		t.Fatal(err)
	}

	if _, err := Verify(
		raw, public, "dev", models,
	); err == nil {

		t.Fatal("tampered payload accepted")
	}
}
