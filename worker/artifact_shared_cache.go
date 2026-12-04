package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

func sharedArtifactRoot() (string, error) {
	root, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}

	if !filepath.IsAbs(root) {
		return "", fmt.Errorf(
			"invalid shared artifact cache root",
		)
	}

	return filepath.Join(
		root, "InferionShared",
	), nil
}

func sharedArtifactDirectory(
	root string,
	extension string,
) string {
	family := "runtimes"

	if extension == ".gguf" {
		family = "models"
	}

	return filepath.Join(
		root,
		"artifacts",
		family,
		"sha256",
	)
}

func isChannelArtifactDirectory(
	dir string,
	extension string,
) bool {
	config, err := os.UserConfigDir()
	if err != nil {
		return false
	}

	relative := filepath.Join(
		"downloads", "sha256",
	)

	if extension == ".gguf" {
		relative = filepath.Join(
			"downloads", "models", "sha256",
		)
	}

	for _, channel := range []string{
		"AICluster",
		"InferionStable",
	} {
		expected := filepath.Join(
			config, channel, relative,
		)

		actual := filepath.Clean(dir)

		if runtime.GOOS == "windows" {
			if strings.EqualFold(actual, expected) {
				return true
			}
		} else if actual == expected {
			return true
		}
	}

	return false
}

func downloadSharedArtifactFrom(
	ctx context.Context,
	p artifactSpec,
	localDir string,
	url string,
	client *http.Client,
) (string, error) {
	if !validArtifactHash(p.SHA256) ||
		p.Size <= 0 ||
		p.Size > p.MaxBytes ||
		p.MaxBytes <= 0 ||
		p.MaxBytes > maxModelArtifactBytes ||
		(p.Extension != ".zip" &&
			p.Extension != ".gguf") {
		return "", fmt.Errorf(
			"invalid artifact metadata",
		)
	}

	// Preserve custom storage paths and unsupported
	// platforms without changing their behavior.
	if (runtime.GOOS != "windows" &&
		runtime.GOOS != "linux") ||
		!isChannelArtifactDirectory(
			localDir, p.Extension,
		) {
		return downloadGenericArtifactFrom(
			ctx, p, localDir, url, client,
		)
	}

	root, err := sharedArtifactRoot()
	if err != nil {
		return "", err
	}

	dir := sharedArtifactDirectory(
		root, p.Extension,
	)

	release, err := acquireArtifactLock(
		ctx,
		filepath.Join(root, "locks"),
		p.SHA256,
	)
	if err != nil {
		return "", err
	}
	defer release()

	return downloadGenericArtifactFrom(
		ctx, p, dir, url, client,
	)
}
