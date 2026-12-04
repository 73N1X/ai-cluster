package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func TestImportVerifiedArtifact(t *testing.T) {
	dir := t.TempDir()

	data := []byte("verified artifact")
	sum := sha256.Sum256(data)

	p := artifactSpec{
		Filename:  "test.gguf",
		SHA256:    hex.EncodeToString(sum[:]),
		Size:      int64(len(data)),
		Extension: ".gguf",
		MaxBytes:  maxModelArtifactBytes,
	}

	source := filepath.Join(dir, "source.gguf")
	target := filepath.Join(dir, "target.gguf")

	if err := os.WriteFile(
		source, data, 0600,
	); err != nil {
		t.Fatal(err)
	}

	if err := importVerifiedArtifact(
		context.Background(), source, target, p,
	); err != nil {
		t.Fatal(err)
	}

	if err := verifyArtifactFile(
		context.Background(), target, p.Size, p.SHA256,
	); err != nil {
		t.Fatal(err)
	}

	// Modifying the imported copy must not alter DEV.
	if err := os.WriteFile(
		target, []byte("changed"), 0600,
	); err != nil {
		t.Fatal(err)
	}

	if err := verifyArtifactFile(
		context.Background(), source, p.Size, p.SHA256,
	); err != nil {
		t.Fatal("Original artifact changed:", err)
	}
}

func TestRejectCorruptLegacyArtifact(t *testing.T) {
	dir := t.TempDir()

	valid := []byte("valid")
	sum := sha256.Sum256(valid)

	p := artifactSpec{
		SHA256: hex.EncodeToString(sum[:]),
		Size:   int64(len(valid)),
	}

	source := filepath.Join(dir, "source")
	target := filepath.Join(dir, "target")

	if err := os.WriteFile(
		source, []byte("wrong"), 0600,
	); err != nil {
		t.Fatal(err)
	}

	if err := importVerifiedArtifact(
		context.Background(), source, target, p,
	); err == nil {
		t.Fatal("Corrupted artifact accepted")
	}

	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatal("Invalid artifact published")
	}
}

func TestCancelledArtifactImport(t *testing.T) {
	ctx, cancel := context.WithCancel(
		context.Background(),
	)
	cancel()

	dir := t.TempDir()

	data := []byte("artifact")
	sum := sha256.Sum256(data)

	p := artifactSpec{
		SHA256: hex.EncodeToString(sum[:]),
		Size:   int64(len(data)),
	}

	source := filepath.Join(dir, "source")
	target := filepath.Join(dir, "target")

	if err := os.WriteFile(
		source, data, 0600,
	); err != nil {
		t.Fatal(err)
	}

	if err := importVerifiedArtifact(
		ctx, source, target, p,
	); err == nil {
		t.Fatal("Cancelled import succeeded")
	}

	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatal("Cancelled artifact published")
	}
}
