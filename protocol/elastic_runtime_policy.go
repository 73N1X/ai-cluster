package protocol

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
)

func ElasticRuntimeDistributionFingerprint(
	d *RuntimeDistribution,
) (string, error) {

	if d == nil || d.ID == "" {
		return "", fmt.Errorf("missing runtime distribution")
	}

	payload, err := json.Marshal(d)

	if err != nil {
		return "", err
	}

	digest := sha256.Sum256(payload)

	return hex.EncodeToString(digest[:]), nil
}

func validElasticRuntimeDigest(value string) bool {

	decoded, err := hex.DecodeString(value)

	return err == nil &&
		len(decoded) == sha256.Size &&
		hex.EncodeToString(decoded) == value
}

// Conservative compatibility identity for the initial
// CUDA RPC adapter.
//
// Different toolkit versions and GPU backend binaries
// are allowed. Core execution and RPC binaries must
// match exactly.
//
// This is not an independent source provenance proof
// or a substitute for physical interoperability tests.
func ElasticRuntimeCoreFingerprint(
	d *RuntimeDistribution,
) (string, error) {

	if d == nil ||
		!validElasticIdentifier(d.ID) ||
		d.Engine != "llama.cpp" ||
		d.Version == "" ||
		d.Backend != "CUDA" ||
		d.OS != "windows" ||
		d.Arch != "amd64" ||
		d.CUDAToolkit <= 0 ||
		d.Executables["server"] != "llama-server.exe" ||
		d.Executables["cli"] != "llama-cli.exe" {

		return "", fmt.Errorf(
			"unsupported elastic CUDA runtime",
		)
	}

	required := []string{
		"llama-server.exe",
		"llama-cli.exe",
		"llama.dll",
		"ggml-rpc-server.exe",
		"ggml-rpc.dll",
		"ggml-base.dll",
		"ggml.dll",
	}

	wanted := make(map[string]bool)

	for _, name := range required {
		wanted[name] = true
	}

	found := make(map[string]RuntimeFile)

	for _, pkg := range d.Packages {

		for _, file := range pkg.Files {

			path := strings.ToLower(file.Path)

			if !wanted[path] {
				continue
			}

			if file.Path != path ||
				file.Size <= 0 ||
				!validElasticRuntimeDigest(file.SHA256) {

				return "", fmt.Errorf(
					"invalid elastic core runtime file",
				)
			}

			if _, exists := found[path]; exists {

				return "", fmt.Errorf(
					"duplicate elastic core runtime file",
				)
			}

			found[path] = file
		}
	}

	files := make([]RuntimeFile, 0, len(required))

	for _, name := range required {

		file, ok := found[name]

		if !ok {
			return "", fmt.Errorf(
				"missing elastic core runtime file: %s",
				name,
			)
		}

		files = append(files, file)
	}

	payload, err := json.Marshal(struct {
		Engine  string
		Version string
		OS      string
		Arch    string
		Files   []RuntimeFile
	}{
		Engine:  d.Engine,
		Version: d.Version,
		OS:      d.OS,
		Arch:    d.Arch,
		Files:   files,
	})

	if err != nil {
		return "", err
	}

	digest := sha256.Sum256(payload)

	return hex.EncodeToString(digest[:]), nil
}

type elasticRuntimePolicyEntry struct {
	distribution string
	core         string
}

// Construct only from trusted, verified catalog data
// and independently authorized approval fingerprints.
//
// Never construct from incoming Worker telemetry.
// Empty approval policy deliberately denies execution.
type ElasticRuntimePolicy struct {
	entries map[string]elasticRuntimePolicyEntry
}

func NewElasticRuntimePolicy(
	distributions []RuntimeDistribution,
	approved map[string]string,
) (*ElasticRuntimePolicy, error) {

	catalog := make(map[string]*RuntimeDistribution)

	for i := range distributions {

		d := &distributions[i]

		if !validElasticIdentifier(d.ID) {
			return nil, fmt.Errorf("invalid catalog runtime ID")
		}

		if _, exists := catalog[d.ID]; exists {

			return nil, fmt.Errorf(
				"duplicate catalog runtime identity",
			)
		}

		catalog[d.ID] = d
	}

	policy := &ElasticRuntimePolicy{
		entries: make(map[string]elasticRuntimePolicyEntry),
	}

	for id, expected := range approved {

		if !validElasticRuntimeDigest(expected) {
			return nil, fmt.Errorf(
				"invalid elastic runtime approval fingerprint",
			)
		}

		d, ok := catalog[id]

		if !ok {
			return nil, fmt.Errorf(
				"approved runtime absent from trusted catalog",
			)
		}

		actual, err :=
			ElasticRuntimeDistributionFingerprint(d)

		if err != nil {
			return nil, err
		}

		if actual != expected {
			return nil, fmt.Errorf(
				"approved runtime distribution changed",
			)
		}

		core, err := ElasticRuntimeCoreFingerprint(d)

		if err != nil {
			return nil, err
		}

		policy.entries[id] = elasticRuntimePolicyEntry{
			distribution: actual,
			core:         core,
		}
	}

	return policy, nil
}

// Verify the exact locally resolved distribution,
// not just the advertised runtime ID.
func (p *ElasticRuntimePolicy) VerifyDistribution(
	d *RuntimeDistribution,
) error {

	if p == nil || d == nil {
		return fmt.Errorf("missing elastic runtime policy")
	}

	entry, ok := p.entries[d.ID]

	if !ok {
		return fmt.Errorf("elastic runtime not approved")
	}

	actual, err :=
		ElasticRuntimeDistributionFingerprint(d)

	if err != nil {
		return err
	}

	if actual != entry.distribution {
		return fmt.Errorf(
			"elastic runtime fingerprint mismatch",
		)
	}

	return nil
}

// The caller separately validates plan structure,
// resource reservations, telemetry and backend limits.
func (p *ElasticRuntimePolicy) ValidatePlan(
	plan *ElasticComputePlan,
) error {

	if p == nil ||
		plan == nil ||
		len(plan.Allocations) == 0 {

		return fmt.Errorf(
			"missing elastic runtime cohort policy",
		)
	}

	var expectedCore string

	for _, a := range plan.Allocations {

		if a.Backend != "CUDA" {
			return fmt.Errorf(
				"unsupported elastic cohort backend",
			)
		}

		entry, ok := p.entries[a.RuntimeID]

		if !ok {
			return fmt.Errorf(
				"elastic cohort contains unapproved runtime",
			)
		}

		if expectedCore == "" {
			expectedCore = entry.core
		}

		if entry.core != expectedCore {

			return fmt.Errorf(
				"incompatible elastic runtime cohort",
			)
		}
	}

	return nil
}
