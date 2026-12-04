package runtimecatalog

import (
	"ai-cluster/protocol"
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"

	"encoding/base64"
	"encoding/hex"
	"encoding/json"

	"fmt"
	"io"
	"regexp"
	"strings"
	"time"
)

const MaxCatalogBytes = 512 * 1024

var runtimeFilenamePattern = regexp.MustCompile(
	`^[A-Za-z0-9][A-Za-z0-9._+-]{0,127}$`,
)

var runtimeVersionPattern = regexp.MustCompile(
	`^b[0-9]{1,12}$`,
)

func SafeFilename(name string) bool {
	if !runtimeFilenamePattern.MatchString(name) ||
		strings.HasSuffix(name, ".") {
		return false
	}

	base := strings.ToUpper(
		strings.SplitN(name, ".", 2)[0],
	)

	switch base {
	case "CON", "PRN", "AUX", "NUL":
		return false
	}

	if len(base) == 4 &&
		(strings.HasPrefix(base, "COM") ||
			strings.HasPrefix(base, "LPT")) &&
		base[3] >= '1' && base[3] <= '9' {
		return false
	}

	return true
}

func ValidArtifactHash(value string) bool {
	raw, err := hex.DecodeString(value)

	return err == nil &&
		len(raw) == sha256.Size &&
		value == strings.ToLower(value)
}

func DecodeStrictJSON(
	data []byte,
	destination any,
) error {
	decoder := json.NewDecoder(bytes.NewReader(data))

	decoder.DisallowUnknownFields()

	if err := decoder.Decode(destination); err != nil {
		return err
	}

	var extra any

	if err := decoder.Decode(&extra); err != io.EOF {
		return fmt.Errorf("unexpected trailing JSON")
	}

	return nil
}

func Verify(
	data []byte,
	publicKey ed25519.PublicKey,
	channel string,
) (*protocol.RuntimeCatalog, error) {
	if len(data) == 0 ||
		len(data) > MaxCatalogBytes {
		return nil, fmt.Errorf("invalid catalog size")
	}

	var envelope struct {
		Payload   string `json:"payload"`
		Signature string `json:"signature"`
	}

	if err := DecodeStrictJSON(
		data, &envelope,
	); err != nil {
		return nil, err
	}

	payload, err := base64.StdEncoding.DecodeString(
		envelope.Payload,
	)

	if err != nil {
		return nil, err
	}

	signature, err := base64.StdEncoding.DecodeString(
		envelope.Signature,
	)

	if err != nil {
		return nil, err
	}

	if len(publicKey) != ed25519.PublicKeySize ||
		len(signature) != ed25519.SignatureSize ||
		!ed25519.Verify(publicKey, payload, signature) {
		return nil, fmt.Errorf("runtime catalog signature rejected")
	}

	var catalog protocol.RuntimeCatalog

	if err := DecodeStrictJSON(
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
	catalog *protocol.RuntimeCatalog,
	channel string,
) error {
	if catalog.Schema != 1 ||
		catalog.Kind != "runtime_catalog" ||
		catalog.Channel != channel ||
		catalog.Sequence == 0 ||
		len(catalog.Runtimes) == 0 ||
		len(catalog.Runtimes) > 16 {
		return fmt.Errorf("invalid runtime catalog metadata")
	}

	published, err := time.Parse(
		time.RFC3339Nano,
		catalog.PublishedAt,
	)

	if err != nil ||
		published.After(time.Now().Add(5*time.Minute)) {
		return fmt.Errorf("invalid catalog timestamp")
	}

	seen := make(map[string]bool)

	for _, distribution := range catalog.Runtimes {
		if seen[distribution.ID] {
			return fmt.Errorf("duplicate runtime ID")
		}

		seen[distribution.ID] = true

		if err := ValidateDistribution(
			&distribution,
		); err != nil {
			return fmt.Errorf(
				"runtime %s: %w",
				distribution.ID, err,
			)
		}
	}

	return nil
}

func ValidateDistribution(
	r *protocol.RuntimeDistribution,
) error {
	if !SafeFilename(r.ID) || strings.Contains(r.ID, "+") ||
		!runtimeVersionPattern.MatchString(r.Version) ||
		r.Engine != "llama.cpp" ||
		r.OS != "windows" ||
		r.Arch != "amd64" ||
		(r.Backend != "CUDA" && r.Backend != "Vulkan") {
		return fmt.Errorf("unsupported runtime distribution")
	}

	switch r.Backend {

	case "CUDA":
		if r.CUDAToolkit < 12000 ||
			r.CUDAToolkit > 20000 ||
			r.MinCUDADriverAPI < 12000 ||
			r.MinCUDADriverAPI > 20000 ||
			r.MinComputeMajor < 1 ||
			r.MinComputeMajor > 99 ||
			r.MinVulkanAPIVersion != 0 {

			return fmt.Errorf("invalid CUDA requirements")
		}

	case "Vulkan":
		if r.MinVulkanAPIVersion < protocol.VulkanAPIVersion12 ||
			r.MinVulkanAPIVersion>>29 != 0 ||
			r.CUDAToolkit != 0 ||
			r.MinCUDADriverAPI != 0 ||
			r.MinComputeMajor != 0 {

			return fmt.Errorf("invalid Vulkan requirements")
		}
	}

	if len(r.Packages) == 0 ||
		len(r.Packages) > 8 {
		return fmt.Errorf("invalid package count")
	}

	var downloadBytes int64
	var installedBytes int64

	files := make(map[string]protocol.RuntimeFile)
	packageNames := make(map[string]bool)

	for _, p := range r.Packages {
		name := strings.ToLower(p.Filename)

		if !SafeFilename(p.Filename) || strings.Contains(p.Filename, "+") ||
			!strings.HasSuffix(name, ".zip") ||
			packageNames[name] ||
			!ValidArtifactHash(p.SHA256) ||
			p.Size <= 0 ||
			p.Size > 2*1024*1024*1024 ||
			p.ExtractedBytes <= 0 ||
			p.ExtractedBytes > 2*1024*1024*1024 ||
			len(p.Files) == 0 ||
			len(p.Files) > 256 {
			return fmt.Errorf("invalid runtime package")
		}

		packageNames[name] = true

		var extracted int64

		for _, file := range p.Files {
			key := strings.ToLower(file.Path)

			if !SafeFilename(file.Path) ||
				!ValidArtifactHash(file.SHA256) ||
				file.Size < 0 ||
				file.Size > 1024*1024*1024 {
				return fmt.Errorf("invalid package file")
			}

			if _, exists := files[key]; exists {
				return fmt.Errorf("duplicate runtime file")
			}

			files[key] = file

			extracted += file.Size
		}

		if extracted != p.ExtractedBytes {
			return fmt.Errorf("package size mismatch")
		}

		downloadBytes += p.Size
		installedBytes += extracted
	}

	if downloadBytes != r.DownloadBytes ||
		installedBytes != r.InstalledBytes ||
		r.RequiredDiskBytes < downloadBytes+installedBytes ||
		r.RequiredDiskBytes > 64*1024*1024*1024 {
		return fmt.Errorf("invalid runtime storage requirements")
	}

	expected := map[string]string{
		"server":    "llama-server.exe",
		"cli":       "llama-cli.exe",
		"benchmark": "llama-bench.exe",
	}

	if len(r.Executables) != len(expected) {
		return fmt.Errorf("invalid executable inventory")
	}

	for role, name := range expected {
		if r.Executables[role] != name {
			return fmt.Errorf("unexpected executable")
		}

		file, exists := files[name]

		if !exists || file.Size == 0 {
			return fmt.Errorf("missing runtime executable")
		}
	}

	for _, name := range []string{
		"llama.dll",
		"ggml.dll",
		"ggml-base.dll",
	} {
		file, exists := files[name]

		if !exists || file.Size == 0 {
			return fmt.Errorf("missing required runtime library")
		}
	}

	if r.Backend == "Vulkan" {

		file, exists := files["ggml-vulkan.dll"]

		if !exists || file.Size == 0 {
			return fmt.Errorf("missing Vulkan backend library")
		}

		return nil
	}

	file, exists := files["ggml-cuda.dll"]

	if !exists || file.Size == 0 {
		return fmt.Errorf("missing CUDA backend library")
	}

	cudaMajor := r.CUDAToolkit / 1000

	for _, name := range []string{
		fmt.Sprintf("cublas64_%d.dll", cudaMajor),
		fmt.Sprintf("cublaslt64_%d.dll", cudaMajor),
		fmt.Sprintf("cudart64_%d.dll", cudaMajor),
	} {
		file, exists := files[name]

		if !exists || file.Size == 0 {
			return fmt.Errorf(
				"missing CUDA dependency: %s",
				name,
			)
		}
	}

	return nil
}
