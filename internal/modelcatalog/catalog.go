package modelcatalog

import (
	"ai-cluster/internal/runtimecatalog"
	"ai-cluster/protocol"
	"bytes"
	"crypto/ed25519"

	"encoding/base64"
	"encoding/json"

	"fmt"
	"io"
	"regexp"
	"strings"
	"time"
)

const MaxCatalogBytes = 512 * 1024

const MaxArtifactBytes int64 = 256 * 1024 * 1024 * 1024

const modelCatalogDomain = "AICluster/ModelCatalog/v1\x00"

var IDPattern = regexp.MustCompile(
	`^[a-z0-9][a-z0-9._-]{0,95}$`,
)

var modelRepositoryPattern = regexp.MustCompile(
	`^[A-Za-z0-9][A-Za-z0-9._-]{0,95}/[A-Za-z0-9][A-Za-z0-9._-]{0,95}$`,
)

var modelRevisionPattern = regexp.MustCompile(
	`^[a-f0-9]{40}$`,
)

var modelFilenamePattern = regexp.MustCompile(
	`^[A-Za-z0-9][A-Za-z0-9._-]{0,190}\.gguf$`,
)

func DecodeJSON(
	data []byte,
	destination any,
) error {
	decoder := json.NewDecoder(
		bytes.NewReader(data),
	)

	decoder.DisallowUnknownFields()

	if err := decoder.Decode(destination); err != nil {
		return err
	}

	var extra any

	if err := decoder.Decode(&extra); err != io.EOF {
		return fmt.Errorf("unexpected trailing JSON data")
	}

	return nil
}

func Verify(
	data []byte,
	key ed25519.PublicKey,
	channel string,
) (*protocol.ModelCatalog, error) {
	if len(data) == 0 ||
		len(data) > MaxCatalogBytes {
		return nil, fmt.Errorf("invalid catalog size")
	}

	var envelope struct {
		Payload   string `json:"payload"`
		Signature string `json:"signature"`
	}

	if err := DecodeJSON(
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
		return nil, fmt.Errorf("invalid model signature")
	}

	if len(key) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("invalid Ed25519 public key")
	}

	message := append(
		[]byte(modelCatalogDomain),
		payload...,
	)

	if !ed25519.Verify(key, message, signature) {
		return nil, fmt.Errorf(
			"model catalog signature verification failed",
		)
	}

	var catalog protocol.ModelCatalog

	if err := DecodeJSON(
		payload, &catalog,
	); err != nil {
		return nil, err
	}

	if err := ValidateCatalog(&catalog, channel); err != nil {
		return nil, err
	}

	return &catalog, nil
}

func ValidateCatalog(
	catalog *protocol.ModelCatalog,
	channel string,
) error {
	if catalog.Schema != 1 ||
		catalog.Kind != "model_catalog" ||
		catalog.Channel != channel ||
		catalog.Sequence == 0 ||
		catalog.Sequence > (1<<63)-1 {
		return fmt.Errorf("invalid model catalog metadata")
	}

	published, err := time.Parse(
		time.RFC3339Nano,
		catalog.PublishedAt,
	)

	if err != nil ||
		published.IsZero() ||
		published.After(time.Now().Add(5*time.Minute)) {
		return fmt.Errorf("invalid catalog timestamp")
	}

	if len(catalog.Models) == 0 ||
		len(catalog.Models) > 64 {
		return fmt.Errorf("invalid model count")
	}

	seen := make(map[string]bool)

	for _, model := range catalog.Models {
		if seen[model.ID] {
			return fmt.Errorf("duplicate model ID")
		}

		seen[model.ID] = true

		if err := ValidateDistribution(
			model,
		); err != nil {
			return fmt.Errorf(
				"model %s: %w",
				model.ID, err,
			)
		}
	}

	return nil
}

func ValidFilename(name string) bool {
	if !modelFilenamePattern.MatchString(name) ||
		strings.Contains(name, "..") {
		return false
	}

	stem := strings.ToLower(
		strings.SplitN(name, ".", 2)[0],
	)

	switch stem {
	case "con", "prn", "aux", "nul",
		"com1", "com2", "com3", "com4", "com5",
		"com6", "com7", "com8", "com9",
		"lpt1", "lpt2", "lpt3", "lpt4", "lpt5",
		"lpt6", "lpt7", "lpt8", "lpt9":
		return false
	}

	return true
}

func ValidateDistribution(
	model protocol.ModelDistribution,
) error {
	if !IDPattern.MatchString(model.ID) ||
		!runtimecatalog.SafeFilename(model.ID) ||
		strings.Contains(model.ID, "+") ||
		strings.Contains(model.ID, "..") ||
		!modelRepositoryPattern.MatchString(
			model.Repository,
		) ||
		strings.Contains(model.Repository, "..") ||
		!modelRevisionPattern.MatchString(
			model.Revision,
		) {
		return fmt.Errorf("invalid model identity")
	}

	if model.Format != "gguf" ||
		len(model.Name) == 0 ||
		len(model.Name) > 256 ||
		len(model.License) == 0 ||
		len(model.License) > 64 ||
		len(model.Architecture) == 0 ||
		len(model.Architecture) > 64 ||
		len(model.Quantization) == 0 ||
		len(model.Quantization) > 32 {
		return fmt.Errorf("invalid model format metadata")
	}

	if model.Parameters == 0 ||
		model.Parameters > 10_000_000_000_000 ||
		model.ContextTokens <= 0 ||
		model.ContextTokens > 2_097_152 ||
		model.DefaultContextTokens <= 0 ||
		model.DefaultContextTokens > model.ContextTokens {
		return fmt.Errorf("invalid model capacity")
	}

	if len(model.Files) == 0 ||
		len(model.Files) > 128 {
		return fmt.Errorf("invalid model artifact count")
	}

	if model.DownloadBytes <= 0 ||
		model.DownloadBytes > MaxArtifactBytes ||
		model.RequiredDiskBytes < model.DownloadBytes ||
		model.RequiredDiskBytes > 2*MaxArtifactBytes ||
		model.RecommendedVRAMBytes == 0 ||
		model.RecommendedVRAMBytes > uint64(
			2*MaxArtifactBytes,
		) {
		return fmt.Errorf("invalid model storage requirements")
	}

	if model.MemoryProfile != nil {

		if err := protocol.ValidateModelMemoryProfile(
			model.MemoryProfile,
		); err != nil {

			return fmt.Errorf("invalid model memory profile: %w", err)
		}

		if _, err := protocol.EstimateProfileMemory(
			model.MemoryProfile,
			model.ContextTokens,
		); err != nil {

			return fmt.Errorf("invalid model memory capacity: %w", err)
		}
	}

	names := make(map[string]bool)
	hashes := make(map[string]bool)

	var total int64
	var entryFound bool

	count := len(model.Files)

	for i, artifact := range model.Files {
		if !ValidFilename(artifact.Filename) ||
			!runtimecatalog.ValidArtifactHash(artifact.SHA256) ||
			artifact.Size <= 0 ||
			artifact.Size > MaxArtifactBytes {
			return fmt.Errorf("invalid model artifact")
		}

		name := strings.ToLower(artifact.Filename)

		if names[name] || hashes[artifact.SHA256] {
			return fmt.Errorf("duplicate model artifact")
		}

		names[name] = true
		hashes[artifact.SHA256] = true

		if artifact.ShardIndex != i+1 ||
			artifact.ShardCount != count {
			return fmt.Errorf("invalid model shard ordering")
		}

		if total > MaxArtifactBytes-artifact.Size {
			return fmt.Errorf("model size exceeds limit")
		}

		total += artifact.Size

		if i == 0 && artifact.Filename == model.EntryFile {
			entryFound = true
		}

		if count > 1 {
			suffix := fmt.Sprintf(
				"-%05d-of-%05d.gguf",
				i+1, count,
			)

			entrySuffix := fmt.Sprintf(
				"-%05d-of-%05d.gguf",
				1, count,
			)

			if !strings.HasSuffix(
				artifact.Filename, suffix,
			) || !strings.HasSuffix(
				model.EntryFile, entrySuffix,
			) {
				return fmt.Errorf("invalid shard filename")
			}

			base := strings.TrimSuffix(
				model.EntryFile, entrySuffix,
			)

			if artifact.Filename != base+suffix {
				return fmt.Errorf("inconsistent shard filenames")
			}
		}
	}

	if total != model.DownloadBytes ||
		!entryFound {
		return fmt.Errorf("inconsistent model inventory")
	}

	return nil
}

func FindDistribution(
	catalog *protocol.ModelCatalog,
	modelID string,
) (*protocol.ModelDistribution, error) {
	if catalog == nil {
		return nil, fmt.Errorf("model catalog unavailable")
	}

	for i := range catalog.Models {
		if catalog.Models[i].ID == modelID {
			return &catalog.Models[i], nil
		}
	}

	return nil, fmt.Errorf("model not authorized by catalog")
}
