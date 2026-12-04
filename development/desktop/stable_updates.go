package main

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"time"
)

//go:embed release-public.pem
var stableReleasePublicKey []byte

var desktopVersion = "0.1.3"
var desktopReleaseSequence = "3"

const stableReleaseOrigin = "https://clusternode.prestapp.xyz/downloads/updates"

const stableManifestLimit = 65536

var stableVersionPattern = regexp.MustCompile(
	`^[0-9]+\.[0-9]+\.[0-9]+$`,
)

type stableReleaseManifest struct {
	Schema      int    `json:"schema"`
	Component   string `json:"component,omitempty"`
	Version     string `json:"version"`
	Sequence    uint64 `json:"sequence"`
	Channel     string `json:"channel"`
	OS          string `json:"os"`
	Arch        string `json:"arch"`
	Filename    string `json:"filename"`
	Size        int64  `json:"size"`
	SHA256      string `json:"sha256"`
	PublishedAt string `json:"published_at"`
}

type stableReleaseResult struct {
	Status      string `json:"status"`
	Version     string `json:"version,omitempty"`
	Sequence    string `json:"sequence,omitempty"`
	Size        int64  `json:"size,omitempty"`
	PublishedAt string `json:"published_at,omitempty"`
}

type desktopDownloadState struct {
	Status     string `json:"status"`
	Version    string `json:"version,omitempty"`
	Downloaded int64  `json:"downloaded"`
	Total      int64  `json:"total"`
	Error      string `json:"error,omitempty"`
}

type stableUpdateState struct {
	Download        desktopDownloadState `json:"download"`
	DesktopVersion  string               `json:"desktop_version"`
	DesktopSequence string               `json:"desktop_sequence"`

	Checking  bool   `json:"checking"`
	CheckedAt string `json:"checked_at,omitempty"`

	Worker  stableReleaseResult `json:"worker"`
	Desktop stableReleaseResult `json:"desktop"`
}

var stableReleaseHTTP = &http.Client{
	Timeout: 15 * time.Second,

	Transport: &http.Transport{
		Proxy: http.ProxyFromEnvironment,

		TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
		},

		TLSHandshakeTimeout:    10 * time.Second,
		ResponseHeaderTimeout:  10 * time.Second,
		MaxResponseHeaderBytes: 16384,
	},

	CheckRedirect: func(
		*http.Request, []*http.Request,
	) error {
		return http.ErrUseLastResponse
	},
}

func stableManifestURL(
	component string,
) (string, error) {

	switch component {

	case "worker":
		return stableReleaseOrigin +
			"/stable/windows/amd64/manifest.json", nil

	case "desktop":
		return stableReleaseOrigin +
			"/desktop/stable/windows/amd64/manifest.json", nil

	default:
		return "", fmt.Errorf("unknown release component")
	}
}

func stableSigningKey() (ed25519.PublicKey, error) {

	block, _ := pem.Decode(stableReleasePublicKey)

	if block == nil {
		return nil, fmt.Errorf("invalid embedded public key")
	}

	key, err := x509.ParsePKIXPublicKey(block.Bytes)

	if err != nil {
		return nil, err
	}

	publicKey, ok := key.(ed25519.PublicKey)

	if !ok || len(publicKey) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("invalid signing key type")
	}

	return publicKey, nil
}

func verifyStableRelease(
	raw []byte,
	publicKey ed25519.PublicKey,
	component string,
) (stableReleaseManifest, error) {

	var manifest stableReleaseManifest

	if len(raw) == 0 ||
		len(raw) > stableManifestLimit ||
		len(publicKey) != ed25519.PublicKeySize {

		return manifest, fmt.Errorf("invalid release envelope")
	}

	var envelope struct {
		Payload   string `json:"payload"`
		Signature string `json:"signature"`
	}

	if err := json.Unmarshal(raw, &envelope); err != nil {
		return manifest, err
	}

	payload, err := base64.StdEncoding.Strict().
		DecodeString(envelope.Payload)

	if err != nil {
		return manifest, err
	}

	signature, err := base64.StdEncoding.Strict().
		DecodeString(envelope.Signature)

	if err != nil {
		return manifest, err
	}

	if !ed25519.Verify(publicKey, payload, signature) {

		return manifest, fmt.Errorf("signature rejected")
	}

	if err := json.Unmarshal(payload, &manifest); err != nil {
		return manifest, err
	}

	if manifest.Schema != 1 ||
		manifest.Channel != "stable" ||
		manifest.OS != "windows" ||
		manifest.Arch != "amd64" ||
		manifest.Sequence == 0 ||
		manifest.Size <= 0 ||
		manifest.Size > 256*1024*1024 ||
		!stableVersionPattern.MatchString(manifest.Version) {

		return manifest, fmt.Errorf("invalid Stable release")
	}

	switch component {

	case "worker":

		if manifest.Component != "" &&
			manifest.Component != "worker" {

			return manifest, fmt.Errorf("wrong component")
		}

		if manifest.Filename !=
			"cluster-worker-"+manifest.Version+".exe" {

			return manifest, fmt.Errorf("invalid Worker filename")
		}

	case "desktop":

		if manifest.Component != "desktop" ||
			manifest.Filename !=
				"inferion-desktop-"+manifest.Version+".exe" {

			return manifest, fmt.Errorf("invalid Desktop release")
		}

	default:

		return manifest, fmt.Errorf("unknown component")
	}

	digest, err := hex.DecodeString(manifest.SHA256)

	if err != nil || len(digest) != sha256.Size {

		return manifest, fmt.Errorf("invalid binary digest")
	}

	if _, err := time.Parse(
		time.RFC3339Nano,
		manifest.PublishedAt,
	); err != nil {

		return manifest, fmt.Errorf("invalid release timestamp")
	}

	return manifest, nil
}

func fetchStableRelease(
	ctx context.Context,
	component string,
) stableReleaseResult {

	failure := stableReleaseResult{
		Status: "check_failed",
	}

	endpoint, err := stableManifestURL(component)

	if err != nil {
		return failure
	}

	key, err := stableSigningKey()

	if err != nil {
		return stableReleaseResult{
			Status: "verification_failed",
		}
	}

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		endpoint,
		nil,
	)

	if err != nil {
		return failure
	}

	req.Header.Set("Accept", "application/json")
	req.Header.Set("Cache-Control", "no-cache")

	response, err := stableReleaseHTTP.Do(req)

	if err != nil {
		return failure
	}

	defer response.Body.Close()

	if response.StatusCode == http.StatusNotFound &&
		component == "desktop" {

		return stableReleaseResult{
			Status: "not_published",
		}
	}

	if response.StatusCode != http.StatusOK {
		return failure
	}

	raw, err := io.ReadAll(
		io.LimitReader(
			response.Body,
			stableManifestLimit+1,
		),
	)

	if err != nil {
		return failure
	}

	manifest, err := verifyStableRelease(
		raw, key, component,
	)

	if err != nil {
		return stableReleaseResult{
			Status: "verification_failed",
		}
	}

	return stableReleaseResult{
		Status:  "verified",
		Version: manifest.Version,

		Sequence: strconv.FormatUint(
			manifest.Sequence, 10,
		),

		Size:        manifest.Size,
		PublishedAt: manifest.PublishedAt,
	}
}
