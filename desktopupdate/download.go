package desktopupdate

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"time"
)

const origin = "https://clusternode.prestapp.xyz/downloads/updates/desktop/stable/windows/amd64"

const manifestLimit = 65536
const binaryLimit = 256 * 1024 * 1024

var versionPattern = regexp.MustCompile(
	`^[0-9]+\.[0-9]+\.[0-9]+$`,
)

var digestPattern = regexp.MustCompile(
	`^[a-f0-9]{64}$`,
)

type Manifest struct {
	Schema      int    `json:"schema"`
	Component   string `json:"component"`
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

type PendingRelease struct {
	Manifest  Manifest
	Directory string
	Binary    string
}

type Progress func(
	downloaded int64,
	total int64,
)

func VerifyManifest(
	raw []byte,
	key ed25519.PublicKey,
) (Manifest, error) {

	var m Manifest

	if len(raw) == 0 ||
		len(raw) > manifestLimit ||
		len(key) != ed25519.PublicKeySize {

		return m, fmt.Errorf("invalid Desktop manifest envelope")
	}

	var envelope struct {
		Payload   string `json:"payload"`
		Signature string `json:"signature"`
	}

	if err := json.Unmarshal(raw, &envelope); err != nil {
		return m, err
	}

	payload, err := base64.StdEncoding.Strict().
		DecodeString(envelope.Payload)

	if err != nil {
		return m, err
	}

	signature, err := base64.StdEncoding.Strict().
		DecodeString(envelope.Signature)

	if err != nil ||
		!ed25519.Verify(key, payload, signature) {

		return m, fmt.Errorf("Desktop signature rejected")
	}

	if err := json.Unmarshal(payload, &m); err != nil {
		return m, err
	}

	if m.Schema != 1 ||
		m.Component != "desktop" ||
		m.Channel != "stable" ||
		m.OS != "windows" ||
		m.Arch != "amd64" ||
		m.Sequence == 0 ||
		m.Size <= 0 ||
		m.Size > binaryLimit ||
		!versionPattern.MatchString(m.Version) ||
		!digestPattern.MatchString(m.SHA256) ||
		m.Filename != "inferion-desktop-"+m.Version+".exe" {

		return m, fmt.Errorf("invalid Desktop release metadata")
	}

	if _, err := time.Parse(
		time.RFC3339Nano, m.PublishedAt,
	); err != nil {

		return m, fmt.Errorf("invalid release timestamp")
	}

	return m, nil
}

func boundedFile(
	path string,
	limit int64,
) ([]byte, error) {

	f, err := os.Open(path)

	if err != nil {
		return nil, err
	}

	defer f.Close()

	raw, err := io.ReadAll(io.LimitReader(f, limit+1))

	if err != nil {
		return nil, err
	}

	if int64(len(raw)) > limit {
		return nil, fmt.Errorf("file exceeds size limit")
	}

	return raw, nil
}

func VerifyBinary(
	path string,
	m Manifest,
) error {

	f, err := os.Open(path)

	if err != nil {
		return err
	}

	defer f.Close()

	hash := sha256.New()

	size, err := io.Copy(
		hash, io.LimitReader(f, m.Size+1),
	)

	if err != nil {
		return err
	}

	if size != m.Size ||
		hex.EncodeToString(hash.Sum(nil)) != m.SHA256 {

		return fmt.Errorf("Desktop executable verification failed")
	}

	return nil
}

func releaseDirectory(
	root string,
	sequence uint64,
) string {

	return filepath.Join(
		root,
		"release-"+strconv.FormatUint(sequence, 10),
	)
}

func verifyPending(
	directory string,
	installed uint64,
	key ed25519.PublicKey,
) (*PendingRelease, error) {

	raw, err := boundedFile(
		filepath.Join(directory, "manifest.json"),
		manifestLimit,
	)

	if err != nil {
		return nil, err
	}

	manifest, err := VerifyManifest(raw, key)

	if err != nil {
		return nil, err
	}

	if manifest.Sequence <= installed {
		return nil, fmt.Errorf("Desktop sequence is not newer")
	}

	binary := filepath.Join(directory, "candidate.exe")

	if err := VerifyBinary(binary, manifest); err != nil {
		return nil, err
	}

	return &PendingRelease{
		Manifest:  manifest,
		Directory: directory,
		Binary:    binary,
	}, nil
}

// Recover the newest verified staged update after restart.
// A partially downloaded directory is never considered ready.
func FindPending(
	root string,
	installed uint64,
	key ed25519.PublicKey,
) (*PendingRelease, error) {

	entries, err := os.ReadDir(root)

	if os.IsNotExist(err) {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	var latest *PendingRelease

	for _, entry := range entries {

		if !entry.IsDir() {
			continue
		}

		directory := filepath.Join(root, entry.Name())

		pending, err := verifyPending(
			directory, installed, key,
		)

		if err != nil {
			continue
		}

		if directory != releaseDirectory(
			root, pending.Manifest.Sequence,
		) {
			continue
		}

		if latest == nil ||
			pending.Manifest.Sequence >
				latest.Manifest.Sequence {

			latest = pending
		}
	}

	return latest, nil
}

func newHTTPClient() *http.Client {

	return &http.Client{
		Timeout: 15 * time.Minute,

		Transport: &http.Transport{
			Proxy: http.ProxyFromEnvironment,

			TLSClientConfig: &tls.Config{
				MinVersion: tls.VersionTLS12,
			},

			DisableCompression:     true,
			TLSHandshakeTimeout:    10 * time.Second,
			ResponseHeaderTimeout:  15 * time.Second,
			MaxResponseHeaderBytes: 16384,
		},

		CheckRedirect: func(
			*http.Request, []*http.Request,
		) error {

			return http.ErrUseLastResponse
		},
	}
}

func get(
	ctx context.Context,
	client *http.Client,
	endpoint string,
) (*http.Response, error) {

	req, err := http.NewRequestWithContext(
		ctx, http.MethodGet, endpoint, nil,
	)

	if err != nil {
		return nil, err
	}

	req.Header.Set("Accept-Encoding", "identity")
	req.Header.Set("Cache-Control", "no-cache")

	response, err := client.Do(req)

	if err != nil {
		return nil, err
	}

	if response.StatusCode != http.StatusOK {

		response.Body.Close()

		return nil, fmt.Errorf(
			"Desktop update HTTP %d",
			response.StatusCode,
		)
	}

	return response, nil
}

func fetchManifest(
	ctx context.Context,
	client *http.Client,
	base string,
) ([]byte, error) {

	ctx, cancel := context.WithTimeout(
		ctx, 20*time.Second,
	)

	defer cancel()

	response, err := get(
		ctx, client, base+"/manifest.json",
	)

	if err != nil {
		return nil, err
	}

	defer response.Body.Close()

	raw, err := io.ReadAll(
		io.LimitReader(response.Body, manifestLimit+1),
	)

	if err != nil {
		return nil, err
	}

	if len(raw) > manifestLimit {
		return nil, fmt.Errorf("manifest too large")
	}

	return raw, nil
}

type progressWriter struct {
	writer   io.Writer
	current  int64
	total    int64
	callback Progress
}

func (p *progressWriter) Write(
	data []byte,
) (int, error) {

	n, err := p.writer.Write(data)

	p.current += int64(n)

	if p.callback != nil {
		p.callback(p.current, p.total)
	}

	return n, err
}

func Stage(
	ctx context.Context,
	root string,
	installed uint64,
	key ed25519.PublicKey,
	progress Progress,
) (*PendingRelease, error) {

	return coordinatedStage(
		ctx, root, installed, key, progress,
	)
}

func stage(
	ctx context.Context,
	client *http.Client,
	base string,
	root string,
	installed uint64,
	key ed25519.PublicKey,
	progress Progress,
) (*PendingRelease, error) {

	raw, err := fetchManifest(ctx, client, base)

	if err != nil {
		return nil, err
	}

	manifest, err := VerifyManifest(raw, key)

	if err != nil {
		return nil, err
	}

	if manifest.Sequence <= installed {
		return nil, nil
	}

	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}

	final := releaseDirectory(root, manifest.Sequence)

	// Reuse a complete verified download.
	if existing, err := verifyPending(
		final, installed, key,
	); err == nil {

		if existing.Manifest != manifest {
			return nil, fmt.Errorf(
				"Desktop release sequence collision",
			)
		}

		return existing, nil
	}

	// Never overwrite an existing conflicting release.
	if _, err := os.Lstat(final); err == nil {

		return nil, fmt.Errorf(
			"Conflicting Desktop staging directory",
		)

	} else if !os.IsNotExist(err) {

		return nil, err
	}

	temporary, err := os.MkdirTemp(
		root, ".download-",
	)

	if err != nil {
		return nil, err
	}

	defer os.RemoveAll(temporary)

	binary := filepath.Join(
		temporary, "candidate.exe",
	)

	response, err := get(
		ctx, client, base+"/"+manifest.Filename,
	)

	if err != nil {
		return nil, err
	}

	defer response.Body.Close()

	if response.ContentLength >= 0 &&
		response.ContentLength != manifest.Size {

		return nil, fmt.Errorf(
			"Desktop download size mismatch",
		)
	}

	output, err := os.OpenFile(
		binary,
		os.O_CREATE|os.O_EXCL|os.O_WRONLY,
		0600,
	)

	if err != nil {
		return nil, err
	}

	hash := sha256.New()

	writer := &progressWriter{
		writer:   io.MultiWriter(output, hash),
		total:    manifest.Size,
		callback: progress,
	}

	if progress != nil {
		progress(0, manifest.Size)
	}

	count, copyErr := io.Copy(
		writer,
		io.LimitReader(
			response.Body, manifest.Size+1,
		),
	)

	syncErr := output.Sync()
	closeErr := output.Close()

	if copyErr != nil {
		return nil, copyErr
	}

	if syncErr != nil {
		return nil, syncErr
	}

	if closeErr != nil {
		return nil, closeErr
	}

	if count != manifest.Size ||
		hex.EncodeToString(hash.Sum(nil)) != manifest.SHA256 {

		return nil, fmt.Errorf(
			"Downloaded Desktop checksum rejected",
		)
	}

	if err := os.WriteFile(
		filepath.Join(temporary, "manifest.json"),
		raw, 0600,
	); err != nil {

		return nil, err
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// The ready directory only appears after verification.
	if err := os.Rename(temporary, final); err != nil {

		// Another process may have staged the same release.
		if existing, verifyErr := verifyPending(
			final, installed, key,
		); verifyErr == nil &&
			existing.Manifest == manifest {

			return existing, nil
		}

		return nil, err
	}

	return verifyPending(final, installed, key)
}
