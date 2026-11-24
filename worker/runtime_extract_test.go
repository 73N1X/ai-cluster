package main

import (
	"ai-cluster/protocol"
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func runtimeTestHash(data []byte) string {
	digest := sha256.Sum256(data)

	return hex.EncodeToString(digest[:])
}

func makeRuntimeTestPackage(
	t *testing.T,
	filename string,
	content []byte,
) (string, protocol.RuntimePackage) {
	t.Helper()

	var buffer bytes.Buffer

	archive := zip.NewWriter(&buffer)

	entry, err := archive.Create(filename)

	if err != nil {
		t.Fatal(err)
	}

	if _, err := entry.Write(content); err != nil {
		t.Fatal(err)
	}

	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}

	data := buffer.Bytes()

	path := filepath.Join(
		t.TempDir(),
		"test-runtime.zip",
	)

	if err := os.WriteFile(
		path, data, 0600,
	); err != nil {
		t.Fatal(err)
	}

	p := protocol.RuntimePackage{
		Filename:       "test-runtime.zip",
		SHA256:         runtimeTestHash(data),
		Size:           int64(len(data)),
		ExtractedBytes: int64(len(content)),
		Files: []protocol.RuntimeFile{
			{
				Path:   filename,
				Size:   int64(len(content)),
				SHA256: runtimeTestHash(content),
			},
		},
	}

	return path, p
}

func TestRuntimeExtractValid(t *testing.T) {
	content := []byte("Runtime test content")

	archive, p := makeRuntimeTestPackage(
		t, "llama.dll", content,
	)

	destination := t.TempDir()

	if err := extractRuntimePackage(
		context.Background(),
		archive,
		destination,
		p,
	); err != nil {
		t.Fatal(err)
	}

	actual, err := os.ReadFile(
		filepath.Join(destination, "llama.dll"),
	)

	if err != nil ||
		!bytes.Equal(actual, content) {
		t.Fatal("Extracted file content mismatch")
	}
}

func TestRuntimeExtractTraversal(t *testing.T) {
	archive, p := makeRuntimeTestPackage(
		t,
		"../outside.dll",
		[]byte("invalid"),
	)

	if err := extractRuntimePackage(
		context.Background(),
		archive,
		t.TempDir(),
		p,
	); err == nil {
		t.Fatal("Unsafe ZIP path accepted")
	}
}

func TestRuntimeExtractHashMismatch(t *testing.T) {
	archive, p := makeRuntimeTestPackage(
		t,
		"llama.dll",
		[]byte("invalid"),
	)

	p.Files[0].SHA256 = runtimeTestHash(
		[]byte("different"),
	)

	destination := t.TempDir()

	if err := extractRuntimePackage(
		context.Background(),
		archive,
		destination,
		p,
	); err == nil {
		t.Fatal("Invalid file hash accepted")
	}

	entries, err := os.ReadDir(destination)

	if err != nil || len(entries) != 0 {
		t.Fatal("Failed extraction left invalid files")
	}
}

func TestRuntimeExtractNoOverwrite(t *testing.T) {
	archive, p := makeRuntimeTestPackage(
		t,
		"llama.dll",
		[]byte("replacement"),
	)

	destination := t.TempDir()

	path := filepath.Join(
		destination, "llama.dll",
	)

	original := []byte("original")

	if err := os.WriteFile(
		path, original, 0600,
	); err != nil {
		t.Fatal(err)
	}

	if err := extractRuntimePackage(
		context.Background(),
		archive,
		destination,
		p,
	); err == nil {
		t.Fatal("Existing file overwritten")
	}

	actual, err := os.ReadFile(path)

	if err != nil ||
		!bytes.Equal(actual, original) {
		t.Fatal("Original file modified")
	}
}

func TestRuntimeInstalledVerification(t *testing.T) {
	archive, p := makeRuntimeTestPackage(
		t,
		"llama.dll",
		[]byte("verified runtime"),
	)

	destination := t.TempDir()

	distribution := &protocol.RuntimeDistribution{
		Packages: []protocol.RuntimePackage{p},
	}

	ctx := context.Background()

	if err := extractRuntimePackage(
		ctx, archive, destination, p,
	); err != nil {
		t.Fatal(err)
	}

	if err := verifyInstalledRuntime(
		ctx, destination, distribution,
	); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(
		filepath.Join(destination, "extra.dll"),
		[]byte("unexpected"),
		0600,
	); err != nil {
		t.Fatal(err)
	}

	if err := verifyInstalledRuntime(
		ctx, destination, distribution,
	); err == nil {
		t.Fatal("Unexpected DLL accepted")
	}
}
