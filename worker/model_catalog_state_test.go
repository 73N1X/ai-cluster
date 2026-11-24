package main

import (
	"context"
	"encoding/json"
	"os"
	"testing"
)

func TestModelCatalogStateReal(t *testing.T) {
	source := os.Getenv(
		"AI_CLUSTER_TEST_MODEL_CATALOG",
	)

	if source == "" {
		t.Skip("Real model catalog not configured")
	}

	data, err := os.ReadFile(source)

	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()

	directory := t.TempDir()

	if err := acceptModelCatalog(
		ctx, data, directory,
	); err != nil {
		t.Fatal(err)
	}

	path := modelCatalogStatePath(directory)

	original, err := os.ReadFile(path)

	if err != nil {
		t.Fatal(err)
	}

	var state modelCatalogState

	if err := json.Unmarshal(
		original, &state,
	); err != nil {
		t.Fatal(err)
	}

	if state.Sequence != 1 ||
		!validArtifactHash(state.SHA256) {
		t.Fatal("Invalid persisted catalog state")
	}

	if err := acceptModelCatalog(
		ctx, data, directory,
	); err != nil {
		t.Fatal("Repeated catalog rejected:", err)
	}

	t.Log("Model catalog persisted")
	t.Log("Identical catalog accepted")

	writeState := func(value modelCatalogState) {
		t.Helper()

		encoded, err := json.Marshal(value)

		if err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(
			path, encoded, 0600,
		); err != nil {
			t.Fatal(err)
		}
	}

	newer := state
	newer.Sequence++

	writeState(newer)

	if err := acceptModelCatalog(
		ctx, data, directory,
	); err == nil {
		t.Fatal("Catalog downgrade accepted")
	}

	t.Log("Catalog downgrade rejected")

	conflict := state

	if conflict.SHA256[0] == 'a' {
		conflict.SHA256 =
			"b" + conflict.SHA256[1:]
	} else {
		conflict.SHA256 =
			"a" + conflict.SHA256[1:]
	}

	writeState(conflict)

	if err := acceptModelCatalog(
		ctx, data, directory,
	); err == nil {
		t.Fatal("Conflicting catalog accepted")
	}

	t.Log("Conflicting catalog sequence rejected")

	if err := os.WriteFile(
		path, []byte("invalid"), 0600,
	); err != nil {
		t.Fatal(err)
	}

	if err := acceptModelCatalog(
		ctx, data, directory,
	); err == nil {
		t.Fatal("Corrupted catalog state accepted")
	}

	t.Log("Corrupted catalog state rejected")
}
