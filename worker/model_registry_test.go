package main

import (
	"context"
	"os"
	"testing"
)

func TestModelRegistryReal(t *testing.T) {
	source := os.Getenv(
		"AI_CLUSTER_TEST_MODEL_CATALOG",
	)

	if source == "" {
		t.Skip("Signed model catalog unavailable")
	}

	data, err := os.ReadFile(source)

	if err != nil {
		t.Fatal(err)
	}

	catalog, err := verifyModelCatalog(data)

	if err != nil {
		t.Fatal(err)
	}

	model := catalog.Models[0]
	directory := t.TempDir()
	ctx := context.Background()

	if err := persistModelRegistry(
		ctx,
		directory,
		data,
		model.ID,
	); err != nil {
		t.Fatal(err)
	}

	restored, sequence, err :=
		loadModelRegistry(
			ctx,
			directory,
			model.ID,
		)

	if err != nil {
		t.Fatal(err)
	}

	if restored.ID != model.ID ||
		restored.Revision != model.Revision ||
		restored.DownloadBytes != model.DownloadBytes ||
		sequence != catalog.Sequence {
		t.Fatal("Model registry identity mismatch")
	}

	t.Log("Signed model registry persisted")
	t.Log("Model revision restored")
	t.Log("Model inventory restored")
	t.Log("Catalog sequence restored")

	// A valid registry alone must not imply that
	// the corresponding GGUF files exist.

	if err := verifyInstalledModel(
		ctx,
		installedModelDirectory(
			directory, *restored,
		),
		*restored,
	); err == nil {
		t.Fatal("Missing model files accepted")
	}

	t.Log("Missing physical model files rejected")

	if _, _, err := loadModelRegistry(
		ctx,
		directory,
		"../../invalid",
	); err == nil {
		t.Fatal("Unsafe registry ID accepted")
	}
}
