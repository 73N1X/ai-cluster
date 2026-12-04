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
	"sync/atomic"
	"testing"
)

func TestArtifactReuseWithoutNetwork(t *testing.T) {
	root := t.TempDir()

	if runtime.GOOS == "windows" {
		t.Setenv("APPDATA", root)
	} else {
		t.Setenv("XDG_CONFIG_HOME", root)
	}

	cases := []struct {
		name      string
		extension string
		relative  string
		maxBytes  int64
	}{
		{
			"model",
			".gguf",
			filepath.Join("downloads", "models", "sha256"),
			maxModelArtifactBytes,
		},
		{
			"runtime",
			".zip",
			filepath.Join("downloads", "sha256"),
			maxArtifactBytes,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := []byte("verified-" + tc.name)
			sum := sha256.Sum256(data)
			digest := hex.EncodeToString(sum[:])

			spec := artifactSpec{
				Filename:  "artifact" + tc.extension,
				SHA256:    digest,
				Size:      int64(len(data)),
				Extension: tc.extension,
				MaxBytes:  tc.maxBytes,
			}

			dev := filepath.Join(
				root, "AICluster", tc.relative,
			)

			stable := filepath.Join(
				root, "InferionStable", tc.relative,
			)

			if err := os.MkdirAll(dev, 0700); err != nil {
				t.Fatal(err)
			}

			original := filepath.Join(
				dev, digest+tc.extension,
			)

			if err := os.WriteFile(
				original, data, 0600,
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

			result, err := downloadGenericArtifactFrom(
				ctx,
				spec,
				stable,
				server.URL,
				server.Client(),
			)

			if err != nil {
				t.Fatal(err)
			}

			expected := filepath.Join(
				stable, digest+tc.extension,
			)

			if result != expected {
				t.Fatalf(
					"Unexpected destination: %s",
					result,
				)
			}

			if requests.Load() != 0 {
				t.Fatal("Unexpected HTTP requests")
			}

			if err := verifyArtifactFile(
				ctx, result, spec.Size, digest,
			); err != nil {
				t.Fatal(err)
			}

			if err := verifyArtifactFile(
				ctx, original, spec.Size, digest,
			); err != nil {
				t.Fatal("DEV artifact modified:", err)
			}

			// Ensure subsequent requests reuse Stable cache.
			if _, err := downloadGenericArtifactFrom(
				ctx,
				spec,
				stable,
				server.URL,
				server.Client(),
			); err != nil {
				t.Fatal(err)
			}

			if requests.Load() != 0 {
				t.Fatal("Cache reuse performed HTTP requests")
			}

			t.Log("Local reuse verified: zero HTTP requests")
		})
	}
}
