package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRuntimeCatalogPersistence(t *testing.T) {
	source := os.Getenv(
		"AI_CLUSTER_TEST_RUNTIME_CATALOG",
	)

	if source == "" {
		t.Skip("Real runtime catalog not configured")
	}

	data, err := os.ReadFile(source)

	if err != nil {
		t.Fatal(err)
	}

	directory := t.TempDir()
	ctx := context.Background()

	if err := acceptRuntimeCatalog(
		ctx, data, directory,
	); err != nil {
		t.Fatal(err)
	}

	if err := acceptRuntimeCatalog(
		ctx, data, directory,
	); err != nil {
		t.Fatal("Identical catalog rejected:", err)
	}

	statePath := filepath.Join(
		directory,
		"runtimes",
		"catalogs",
		updateChannel,
		"accepted.json",
	)

	raw, err := os.ReadFile(statePath)

	if err != nil {
		t.Fatal(err)
	}

	var state runtimeCatalogState

	if err := json.Unmarshal(
		raw, &state,
	); err != nil {
		t.Fatal(err)
	}

	original := state

	state.SHA256 = strings.Repeat("0", 64)

	conflicting, err := json.Marshal(state)

	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(
		statePath, conflicting, 0600,
	); err != nil {
		t.Fatal(err)
	}

	if err := acceptRuntimeCatalog(
		ctx, data, directory,
	); err == nil {
		t.Fatal("Conflicting catalog accepted")
	}

	state = original
	state.Sequence++

	newer, err := json.Marshal(state)

	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(
		statePath, newer, 0600,
	); err != nil {
		t.Fatal(err)
	}

	if err := acceptRuntimeCatalog(
		ctx, data, directory,
	); err == nil {
		t.Fatal("Catalog downgrade accepted")
	}

	t.Log("Catalog persistence validated")
	t.Log("Conflicting sequence rejected")
	t.Log("Catalog downgrade rejected")
}
