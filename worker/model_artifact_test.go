package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestModelArtifactDownload(t *testing.T) {
	data := append(
		[]byte("GGUF"),
		bytes.Repeat([]byte("model-test"), 4096)...,
	)

	spec := artifactSpec{
		Filename:  "model-test.gguf",
		SHA256:    runtimeTestHash(data),
		Size:      int64(len(data)),
		Extension: ".gguf",
		MaxBytes:  maxModelArtifactBytes,
	}

	var requests atomic.Int32

	server := httptest.NewServer(
		http.HandlerFunc(func(
			w http.ResponseWriter,
			r *http.Request,
		) {
			requests.Add(1)
			w.Write(data)
		}),
	)

	defer server.Close()

	directory := t.TempDir()

	path, err := downloadGenericArtifactFrom(
		context.Background(),
		spec,
		directory,
		server.URL,
		server.Client(),
	)

	if err != nil {
		t.Fatal(err)
	}

	if filepath.Ext(path) != ".gguf" {
		t.Fatal("Invalid model extension")
	}

	content, err := os.ReadFile(path)

	if err != nil ||
		!bytes.Equal(content, data) {
		t.Fatal("Model artifact content mismatch")
	}

	cached, err := downloadGenericArtifactFrom(
		context.Background(),
		spec,
		directory,
		server.URL,
		server.Client(),
	)

	if err != nil || cached != path {
		t.Fatal("Model artifact cache failed")
	}

	if requests.Load() != 1 {
		t.Fatal("Model downloaded more than once")
	}

	t.Log("GGUF artifact downloaded and verified")
	t.Log("GGUF cache reused successfully")
}

func TestModelArtifactRejectInvalidExtension(t *testing.T) {
	spec := artifactSpec{
		Filename:  "model.exe",
		SHA256:    strings.Repeat("a", 64),
		Size:      100,
		Extension: ".exe",
		MaxBytes:  maxModelArtifactBytes,
	}

	_, err := downloadGenericArtifactFrom(
		context.Background(),
		spec,
		t.TempDir(),
		"http://127.0.0.1:1",
		http.DefaultClient,
	)

	if err == nil {
		t.Fatal("Unauthorized artifact extension accepted")
	}
}

func TestModelArtifactRejectExcessiveSize(t *testing.T) {
	spec := artifactSpec{
		Filename:  "model.gguf",
		SHA256:    strings.Repeat("a", 64),
		Size:      maxModelArtifactBytes + 1,
		Extension: ".gguf",
		MaxBytes:  maxModelArtifactBytes,
	}

	_, err := downloadGenericArtifactFrom(
		context.Background(),
		spec,
		t.TempDir(),
		"http://127.0.0.1:1",
		http.DefaultClient,
	)

	if err == nil {
		t.Fatal("Oversized model accepted")
	}
}
