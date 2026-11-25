package main

import (
	"ai-cluster/internal/modelcatalog"
	"ai-cluster/internal/trust"
	"ai-cluster/protocol"
	"os"
	"testing"
)

func TestSignedModelCatalogTransition(t *testing.T) {

	history := os.Getenv("AI_CLUSTER_TEST_CATALOG_HISTORY")
	fixture := os.Getenv("AI_CLUSTER_TEST_CATALOG_V2")

	if history == "" && fixture == "" {
		t.Skip("Signed catalog integration fixtures not configured")
	}

	if history == "" || fixture == "" {
		t.Fatal("Both catalog integration fixture paths are required")
	}

	previous := masterModelCatalog

	t.Cleanup(func() {
		masterModelCatalog = previous
	})

	t.Setenv(
		"CLUSTER_MODEL_CATALOG_HISTORY",
		history,
	)

	key, err := trust.PublicKey()
	if err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(
		fixture,
	)
	if err != nil {
		t.Fatal(err)
	}

	catalog, err := modelcatalog.Verify(raw, key, "dev")
	if err != nil {
		t.Fatal(err)
	}

	if catalog.Sequence != 2 || len(catalog.Models) != 2 {
		t.Fatal("Unexpected catalog inventory")
	}

	masterModelCatalog = catalog

	oldID := "qwen2.5-coder-7b-instruct-q4_k_m"
	newID := "qwen3-4b-instruct-2507-q4_k_m"

	model, err := modelResultDistribution(oldID, 1)
	if err != nil {
		t.Fatal(err)
	}

	job := &protocol.Job{
		Type:            protocol.JobModelProvision,
		ModelID:         oldID,
		CatalogSequence: 1,
	}

	result := &protocol.JobResult{
		Status: protocol.JobCompleted,
		Model: &protocol.ModelProvisionResult{
			ModelID:         oldID,
			CatalogSequence: 1,
			Installed:       true,
			Verified:        true,
			FilesVerified:   len(model.Files),
			TotalBytes:      model.DownloadBytes,
			DurationMS:      6000000,
		},
	}

	if err := validateModelJobResult(job, result); err != nil {
		t.Fatal(err)
	}

	t.Log("PASS: Zen-PC historical completion accepted")

	if _, err := modelResultDistribution(newID, 2); err != nil {
		t.Fatal(err)
	}

	t.Log("PASS: Qwen3 authorized under sequence 2")

	if _, err := modelResultDistribution(newID, 1); err == nil {
		t.Fatal("Qwen3 incorrectly authorized under sequence 1")
	}

	t.Log("PASS: Unauthorized historical model rejected")

	if _, err := modelResultDistribution(oldID, 3); err == nil {
		t.Fatal("Future catalog incorrectly accepted")
	}

	t.Log("PASS: Future catalog rejected")
}
