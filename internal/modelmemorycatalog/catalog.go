package modelmemorycatalog

import (
	"ai-cluster/internal/modelcatalog"
	"ai-cluster/protocol"
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
	"time"
)

const MaxCatalogBytes = 512 * 1024

const signatureDomain = "AICluster/ModelMemoryCatalog/v1\x00"

func Verify(
	data []byte,
	key ed25519.PublicKey,
	channel string,
	models *protocol.ModelCatalog,
) (*protocol.ModelMemoryCatalog, error) {

	if len(data) == 0 ||
		len(data) > MaxCatalogBytes ||
		len(key) != ed25519.PublicKeySize {

		return nil, fmt.Errorf("invalid memory catalog envelope")
	}

	var envelope struct {
		Payload   string `json:"payload"`
		Signature string `json:"signature"`
	}

	if err := modelcatalog.DecodeJSON(
		data, &envelope,
	); err != nil {

		return nil, err
	}

	payload, err := base64.StdEncoding.Strict().
		DecodeString(envelope.Payload)

	if err != nil {
		return nil, err
	}

	signature, err := base64.StdEncoding.Strict().
		DecodeString(envelope.Signature)

	if err != nil ||
		len(signature) != ed25519.SignatureSize {

		return nil, fmt.Errorf("invalid memory catalog signature")
	}

	message := append(
		[]byte(signatureDomain),
		payload...,
	)

	if !ed25519.Verify(key, message, signature) {

		return nil, fmt.Errorf(
			"memory catalog signature verification failed",
		)
	}

	var catalog protocol.ModelMemoryCatalog

	if err := modelcatalog.DecodeJSON(
		payload, &catalog,
	); err != nil {

		return nil, err
	}

	if err := ValidateCatalog(
		&catalog, channel, models,
	); err != nil {

		return nil, err
	}

	return &catalog, nil
}

// ValidateCatalog checks profile identities against an
// already authenticated model distribution catalog.
func ValidateCatalog(
	catalog *protocol.ModelMemoryCatalog,
	channel string,
	models *protocol.ModelCatalog,
) error {

	if catalog == nil ||
		models == nil ||
		(channel != "dev" && channel != "stable") ||
		models.Channel != channel ||
		catalog.Schema != 1 ||
		catalog.Kind != "model_memory_catalog" ||
		catalog.Channel != channel ||
		catalog.Sequence == 0 ||
		catalog.Sequence > (1<<63)-1 {

		return fmt.Errorf("invalid memory catalog metadata")
	}

	published, err := time.Parse(
		time.RFC3339Nano,
		catalog.PublishedAt,
	)

	if err != nil ||
		published.IsZero() ||
		published.After(time.Now().Add(5*time.Minute)) {

		return fmt.Errorf("invalid memory catalog timestamp")
	}

	if len(catalog.Profiles) == 0 ||
		len(catalog.Profiles) > 64 ||
		len(catalog.Profiles) > len(models.Models) {

		return fmt.Errorf("invalid memory profile count")
	}

	seen := make(map[string]bool)

	for _, entry := range catalog.Profiles {

		if seen[entry.ModelID] {

			return fmt.Errorf(
				"duplicate memory profile: %s",
				entry.ModelID,
			)
		}

		seen[entry.ModelID] = true

		model, err := modelcatalog.FindDistribution(
			models, entry.ModelID,
		)

		if err != nil {
			return err
		}

		if err := validateEntry(
			&entry, model,
		); err != nil {

			return fmt.Errorf(
				"model %s: %w",
				entry.ModelID, err,
			)
		}
	}

	return nil
}

func validateEntry(
	entry *protocol.ModelMemoryCatalogEntry,
	model *protocol.ModelDistribution,
) error {

	if entry == nil ||
		model == nil ||
		entry.ModelID != model.ID ||
		entry.Revision != model.Revision ||
		entry.Architecture != model.Architecture {

		return fmt.Errorf("memory profile identity mismatch")
	}

	if len(entry.Artifacts) == 0 ||
		len(entry.Artifacts) != len(model.Files) {

		return fmt.Errorf("memory profile artifact inventory mismatch")
	}

	for i, artifact := range entry.Artifacts {

		expected := model.Files[i]

		if artifact.Filename != expected.Filename ||
			artifact.SHA256 != expected.SHA256 ||
			artifact.Size != expected.Size {

			return fmt.Errorf("memory profile artifact mismatch")
		}
	}

	if err := protocol.ValidateModelMemoryProfile(
		&entry.MemoryProfile,
	); err != nil {

		return err
	}

	candidate := *model

	profile := entry.MemoryProfile

	candidate.MemoryProfile = &profile

	_, err := protocol.EstimateSingleGPUInferenceVRAM(
		&candidate,
		min(model.ContextTokens, protocol.MaxInferenceContext),
	)

	return err
}

// ApplyProfile returns a separate distribution value.
// The authenticated distribution catalog is not mutated.
//
// The memory catalog must have been authenticated by Verify.
func ApplyProfile(
	catalog *protocol.ModelMemoryCatalog,
	model *protocol.ModelDistribution,
) (*protocol.ModelDistribution, bool, error) {

	if model == nil {
		return nil, false, fmt.Errorf("missing model distribution")
	}

	result := *model

	// Only the independent authenticated catalog
	// may supply an active memory profile.
	result.MemoryProfile = nil

	if catalog == nil {
		return &result, false, nil
	}

	for _, entry := range catalog.Profiles {

		if entry.ModelID != model.ID {
			continue
		}

		if err := validateEntry(
			&entry, model,
		); err != nil {

			return nil, false, err
		}

		profile := entry.MemoryProfile

		result.MemoryProfile = &profile

		return &result, true, nil
	}

	return &result, false, nil
}
