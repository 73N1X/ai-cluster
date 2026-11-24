package main

import (
	"ai-cluster/protocol"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"
)

func allowedModelDownloadURL(u *url.URL) bool {
	if u == nil ||
		u.Scheme != "https" ||
		u.User != nil ||
		u.Fragment != "" {
		return false
	}

	if u.Port() != "" && u.Port() != "443" {
		return false
	}

	host := strings.ToLower(u.Hostname())

	switch host {
	case "huggingface.co",
		"cdn-lfs.huggingface.co",
		"cdn-lfs-us-1.huggingface.co",
		"cdn-lfs-eu-1.huggingface.co",
		"cas-bridge.xethub.hf.co",
		"us.aws.cdn.hf.co",
		"eu.aws.cdn.hf.co":
		return true
	}

	return false
}

func modelRedirectPolicy(
	req *http.Request,
	via []*http.Request,
) error {
	if len(via) >= 5 {
		return fmt.Errorf("too many model redirects")
	}

	if !allowedModelDownloadURL(req.URL) {
		return fmt.Errorf("unauthorized model redirect")
	}

	req.Header.Del("Authorization")
	req.Header.Del("Cookie")
	req.Header.Del("Proxy-Authorization")
	req.Header.Del("Referer")

	if len(via) > 0 {
		original := via[0]

		if value := original.Header.Get("Range"); value != "" {
			req.Header.Set("Range", value)
		}
	}

	req.Header.Set("Accept-Encoding", "identity")

	return nil
}

var modelArtifactClient = &http.Client{
	Transport:     newUpdateTransport(),
	Timeout:       6 * time.Hour,
	CheckRedirect: modelRedirectPolicy,
}

func modelArtifactURL(
	model protocol.ModelDistribution,
	artifact protocol.ModelArtifact,
) (string, error) {
	if err := validateModelDistribution(model); err != nil {
		return "", err
	}

	authorized := false

	for _, file := range model.Files {
		if file == artifact {
			authorized = true
			break
		}
	}

	if !authorized {
		return "", fmt.Errorf("artifact not authorized")
	}

	return fmt.Sprintf(
		"https://huggingface.co/%s/resolve/%s/%s",
		model.Repository,
		model.Revision,
		artifact.Filename,
	), nil
}

func downloadModelArtifact(
	ctx context.Context,
	model protocol.ModelDistribution,
	artifact protocol.ModelArtifact,
	dataDir string,
) (string, error) {
	source, err := modelArtifactURL(model, artifact)

	if err != nil {
		return "", err
	}

	path, err := downloadGenericArtifactFrom(
		ctx,
		artifactSpec{
			Filename:  artifact.Filename,
			SHA256:    artifact.SHA256,
			Size:      artifact.Size,
			Extension: ".gguf",
			MaxBytes:  maxModelArtifactBytes,
		},
		filepath.Join(
			dataDir,
			"downloads",
			"models",
			"sha256",
		),
		source,
		modelArtifactClient,
	)

	if err != nil {
		// HTTP errors can contain temporary signed URLs.
		// Do not forward those URLs to logs or the Master.
		if ctx.Err() != nil {
			return "", ctx.Err()
		}

		return "", fmt.Errorf(
			"model artifact transfer or verification failed: %s",
			artifact.Filename,
		)
	}

	return path, nil
}
