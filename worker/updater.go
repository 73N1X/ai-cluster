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
	"net"
	"net/http"
	"os"
	"regexp"
	"runtime"
	"strconv"
	"time"
)

//go:embed update-public.pem
var updatePublicKey []byte

var updateChannel = "dev"
var releaseSequence = "2"

const updateBase = "https://clusternode.prestapp.xyz/downloads/updates"

var updateVersionPattern = regexp.MustCompile(
	`^[0-9]+\.[0-9]+\.[0-9]+(-dev)?$`,
)

func newUpdateTransport() *http.Transport {
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)

	return &http.Transport{
		Proxy: http.ProxyFromEnvironment,

		DialContext: (&net.Dialer{
			Timeout:   15 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,

		Protocols: protocols,

		TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
			NextProtos: []string{"http/1.1"},
		},

		TLSNextProto: map[string]func(
			string, *tls.Conn,
		) http.RoundTripper{},

		ForceAttemptHTTP2:     false,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 20 * time.Second,
		ExpectContinueTimeout: time.Second,
		DisableKeepAlives:     true,
	}
}

var updateClient = &http.Client{
	Transport: newUpdateTransport(),
	Timeout:   30 * time.Minute,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

type UpdateManifest struct {
	signedEnvelope []byte
	Schema         int    `json:"schema"`
	Version        string `json:"version"`
	Sequence       uint64 `json:"sequence"`
	Channel        string `json:"channel"`
	OS             string `json:"os"`
	Arch           string `json:"arch"`
	Filename       string `json:"filename"`
	Size           int64  `json:"size"`
	SHA256         string `json:"sha256"`
	PublishedAt    string `json:"published_at"`
}

func updateURL() string {
	return fmt.Sprintf("%s/%s/%s/%s",
		updateBase, updateChannel,
		runtime.GOOS, runtime.GOARCH)
}

func verifyUpdateManifest(data []byte) (*UpdateManifest, error) {
	var envelope struct {
		Payload   string `json:"payload"`
		Signature string `json:"signature"`
	}

	if err := json.Unmarshal(data, &envelope); err != nil {
		return nil, err
	}

	payload, err := base64.StdEncoding.DecodeString(envelope.Payload)
	if err != nil {
		return nil, err
	}

	signature, err := base64.StdEncoding.DecodeString(envelope.Signature)
	if err != nil {
		return nil, err
	}

	block, _ := pem.Decode(updatePublicKey)
	if block == nil {
		return nil, fmt.Errorf("invalid embedded public key")
	}

	key, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, err
	}

	publicKey, ok := key.(ed25519.PublicKey)
	if !ok || !ed25519.Verify(publicKey, payload, signature) {
		return nil, fmt.Errorf("update signature rejected")
	}

	var manifest UpdateManifest

	if err := json.Unmarshal(payload, &manifest); err != nil {
		return nil, err
	}

	if manifest.Schema != 1 ||
		manifest.Channel != updateChannel ||
		manifest.OS != runtime.GOOS ||
		manifest.Arch != runtime.GOARCH ||
		manifest.Sequence == 0 ||
		manifest.Size <= 0 ||
		manifest.Size > 256*1024*1024 {
		return nil, fmt.Errorf("invalid update metadata")
	}

	if !updateVersionPattern.MatchString(manifest.Version) {
		return nil, fmt.Errorf("invalid update version")
	}

	if manifest.Filename != "cluster-worker-"+manifest.Version+".exe" {
		return nil, fmt.Errorf("invalid update filename")
	}

	digest, err := hex.DecodeString(manifest.SHA256)
	if err != nil || len(digest) != sha256.Size {
		return nil, fmt.Errorf("invalid update hash")
	}

	manifest.signedEnvelope = append([]byte(nil), data...)
	return &manifest, nil
}

func checkForUpdate(ctx context.Context) (*UpdateManifest, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(
		ctx, http.MethodGet, updateURL()+"/manifest.json", nil,
	)
	if err != nil {
		return nil, err
	}

	resp, err := updateClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("update server HTTP %d", resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, 65537))
	if err != nil {
		return nil, err
	}

	if len(data) > 65536 {
		return nil, fmt.Errorf("update manifest too large")
	}

	manifest, err := verifyUpdateManifest(data)
	if err != nil {
		return nil, err
	}

	current, err := strconv.ParseUint(releaseSequence, 10, 64)
	if err != nil {
		return nil, err
	}

	if manifest.Sequence <= current {
		return nil, nil
	}

	return manifest, nil
}

func downloadUpdate(
	ctx context.Context,
	manifest *UpdateManifest,
	dir string,
) (string, error) {

	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	req, err := http.NewRequestWithContext(
		ctx, http.MethodGet,
		updateURL()+"/"+manifest.Filename, nil,
	)
	if err != nil {
		return "", err
	}

	resp, err := updateClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return "", fmt.Errorf("download HTTP %d", resp.StatusCode)
	}

	file, err := os.CreateTemp(dir, ".update-*.tmp")
	if err != nil {
		return "", err
	}

	defer os.Remove(file.Name())
	defer file.Close()

	progress := monitorUpdateDownload(
		ctx, cancel, resp.Body, manifest.Size,
	)

	hash := sha256.New()

	size, err := io.Copy(
		io.MultiWriter(file, hash),
		io.LimitReader(progress, manifest.Size+1),
	)

	if err != nil {
		return "", err
	}

	if size != manifest.Size {
		return "", fmt.Errorf("update size mismatch")
	}

	if hex.EncodeToString(hash.Sum(nil)) != manifest.SHA256 {
		return "", fmt.Errorf("update SHA256 mismatch")
	}

	if err := file.Sync(); err != nil {
		return "", err
	}

	if err := file.Close(); err != nil {
		return "", err
	}

	target := file.Name() + ".exe"

	if err := os.Rename(file.Name(), target); err != nil {
		return "", err
	}

	return target, nil
}
