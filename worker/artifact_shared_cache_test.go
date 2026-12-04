//go:build windows || linux

package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
)

func TestSharedArtifactCacheAcrossChannels(t *testing.T) {
	config := t.TempDir()
	cache := t.TempDir()

	if runtime.GOOS == "windows" {
		t.Setenv("APPDATA", config)
		t.Setenv("LOCALAPPDATA", cache)
	} else {
		t.Setenv("XDG_CONFIG_HOME", config)
		t.Setenv("XDG_CACHE_HOME", cache)
	}

	for _, extension := range []string{
		".gguf", ".zip",
	} {
		t.Run(extension, func(t *testing.T) {
			data := []byte(
				"shared verified artifact" + extension,
			)

			sum := sha256.Sum256(data)

			spec := artifactSpec{
				Filename:  "artifact" + extension,
				SHA256:    hex.EncodeToString(sum[:]),
				Size:      int64(len(data)),
				Extension: extension,
				MaxBytes:  maxArtifactBytes,
			}

			relative := filepath.Join(
				"downloads", "sha256",
			)

			if extension == ".gguf" {
				relative = filepath.Join(
					"downloads", "models", "sha256",
				)
			}

			dev := filepath.Join(
				config, "AICluster", relative,
			)

			stable := filepath.Join(
				config, "InferionStable", relative,
			)

			if err := os.MkdirAll(
				dev, 0700,
			); err != nil {
				t.Fatal(err)
			}

			source := filepath.Join(
				dev, spec.SHA256+extension,
			)

			if err := os.WriteFile(
				source, data, 0600,
			); err != nil {
				t.Fatal(err)
			}

			var requests atomic.Int64

			server := httptest.NewServer(
				http.HandlerFunc(
					func(w http.ResponseWriter, r *http.Request) {
						requests.Add(1)

						http.Error(
							w,
							"network must not be used",
							http.StatusInternalServerError,
						)
					},
				),
			)
			defer server.Close()

			ctx := context.Background()

			root, err := sharedArtifactRoot()
			if err != nil {
				t.Fatal(err)
			}

			expected := filepath.Join(
				sharedArtifactDirectory(
					root, extension,
				),
				spec.SHA256+extension,
			)

			var wg sync.WaitGroup

			for _, channel := range []string{
				stable, dev,
			} {
				wg.Add(1)

				go func(dir string) {
					defer wg.Done()

					result, err := downloadSharedArtifactFrom(
						ctx,
						spec,
						dir,
						server.URL,
						server.Client(),
					)

					if err != nil {
						t.Error(err)
						return
					}

					if result != expected {
						t.Errorf(
							"Unexpected shared path: %s",
							result,
						)
					}
				}(channel)
			}

			wg.Wait()

			if requests.Load() != 0 {
				t.Fatal("Unexpected HTTP requests")
			}

			if err := verifyArtifactFile(
				ctx,
				expected,
				spec.Size,
				spec.SHA256,
			); err != nil {
				t.Fatal(err)
			}

			if err := verifyArtifactFile(
				ctx,
				source,
				spec.Size,
				spec.SHA256,
			); err != nil {
				t.Fatal("Original artifact modified:", err)
			}

			t.Log(
				"Both channels resolved the same shared artifact",
			)
		})
	}
}

func TestSharedArtifactRejectsInvalidMetadata(t *testing.T) {
	_, err := downloadSharedArtifactFrom(
		context.Background(),
		artifactSpec{
			SHA256:    "../invalid",
			Extension: ".gguf",
			Size:      1,
			MaxBytes:  maxModelArtifactBytes,
		},
		t.TempDir(),
		"",
		nil,
	)

	if err == nil {
		t.Fatal("Invalid artifact metadata accepted")
	}
}
