package main

import (
	"encoding/json"
	"os"
	"testing"
)

func TestRuntimeCatalogReal(t *testing.T) {
	path := os.Getenv("AI_CLUSTER_TEST_RUNTIME_CATALOG")

	if path == "" {
		t.Skip("No real runtime catalog configured")
	}

	data, err := os.ReadFile(path)

	if err != nil {
		t.Fatal(err)
	}

	catalog, err := verifyRuntimeCatalog(data)

	if err != nil {
		t.Fatal(err)
	}

	if len(catalog.Runtimes) != 1 {
		t.Fatal("Unexpected distribution count")
	}

	distribution := catalog.Runtimes[0]

	if distribution.ID !=
		"llama-b12674-cuda13.5-win-amd64" {
		t.Fatal("Unexpected runtime ID")
	}

	if distribution.DownloadBytes != 652126608 ||
		distribution.InstalledBytes != 837235309 {
		t.Fatal("Unexpected runtime size")
	}

	t.Logf(
		"Verified runtime: %s",
		distribution.ID,
	)

	var envelope map[string]string

	if err := json.Unmarshal(
		data, &envelope,
	); err != nil {
		t.Fatal(err)
	}

	signature := envelope["signature"]

	replacement := "A"

	if signature[0] == 'A' {
		replacement = "B"
	}

	envelope["signature"] =
		replacement + signature[1:]

	tampered, err := json.Marshal(envelope)

	if err != nil {
		t.Fatal(err)
	}

	if _, err := verifyRuntimeCatalog(
		tampered,
	); err == nil {
		t.Fatal("Tampered signature accepted")
	}

	t.Log("Tampered signature correctly rejected")
}

func TestRuntimeFilenameSafety(t *testing.T) {
	invalid := []string{
		"../evil.exe",
		`..\evil.exe`,
		"/evil.exe",
		`C:\evil.exe`,
		"file.dll:stream",
		"CON.exe",
		"NUL.dll",
		"COM1.exe",
		"LPT9.dll",
		"file.dll.",
		"file.dll ",
		"",
	}

	for _, name := range invalid {
		if safeRuntimeFilename(name) {
			t.Fatalf("Unsafe filename accepted: %q", name)
		}
	}

	for _, name := range []string{
		"llama-server.exe",
		"ggml-cuda.dll",
		"cublasLt64_13.dll",
		"LICENSE-LLVM-OpenMP",
	} {
		if !safeRuntimeFilename(name) {
			t.Fatalf("Valid filename rejected: %q", name)
		}
	}
}
