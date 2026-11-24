package main

import (
	"ai-cluster/protocol"
	"context"
	"strings"
	"testing"
	"time"
)

func TestInferencePerformanceProfileLookup(t *testing.T) {

	setupJobTest(t)

	ctx := context.Background()

	const gpu = "GPU-11111111-1111-1111-1111-111111111111"
	const runtimeID = "llama-b12674-vulkan-win-amd64"
	const driverUUID = "7bae5eb392a1529290f25ac28b6be181"
	const mib uint64 = 1024 * 1024

	workerID := strings.Repeat("a", 32)
	credential := strings.Repeat("b", 64)
	jobID := strings.Repeat("c", 64)

	insertJobTestNode(
		t, workerID, credential, "100.64.0.10",
	)

	now := time.Now().Unix()

	_, err := db.Exec(`
        INSERT INTO jobs (
            id, type, status, worker_id,
            target_node_id, created_at, expires_at,
            model_id, catalog_sequence
        ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
    `,
		jobID,
		protocol.JobInference,
		protocol.JobCompleted,
		workerID,
		workerID,
		now,
		now+720,
		"test-model",
		1,
	)

	if err != nil {
		t.Fatal(err)
	}

	request, ok := protocol.PerformanceVulkanBenchmarkRequest(
		protocol.PerformanceBasicV1,
		gpu,
		runtimeID,
		protocol.VulkanAPIVersion12,
		driverUUID,
		123456,
	)

	if !ok {
		t.Fatal("Invalid benchmark fixture")
	}

	job := &protocol.Job{
		ID:              jobID,
		Type:            protocol.JobInference,
		Status:          protocol.JobCompleted,
		WorkerID:        workerID,
		TargetNodeID:    workerID,
		ModelID:         "test-model",
		CatalogSequence: 1,
		Inference:       request,
	}

	result := &protocol.JobResult{
		JobID:  jobID,
		Status: protocol.JobCompleted,

		Inference: &protocol.InferenceResult{
			Backend:              "Vulkan",
			GPUUUID:              gpu,
			RuntimeID:            runtimeID,
			ModelID:              "test-model",
			ModelCatalogSequence: 1,

			VulkanAPIVersion:    protocol.VulkanAPIVersion12,
			VulkanDriverUUID:    driverUUID,
			VulkanDriverVersion: 123456,

			ContextTokens:   1024,
			PromptTokens:    72,
			GeneratedTokens: 256,

			PromptTokensPerSecond: 21.70,
			TokensPerSecond:       46.70,

			StartupMS:    3002,
			GenerationMS: 5482,
			DurationMS:   14652,

			VRAMTotalBytes:      8192 * mib,
			VRAMFreeBeforeBytes: 7000 * mib,
			VRAMEstimatedBytes:  5500 * mib,

			VulkanModelBufferBytes:   4168 * mib,
			VulkanKVBufferBytes:      56 * mib,
			VulkanComputeBufferBytes: 35 * mib,
		},
	}

	tx, err := db.BeginTx(ctx, nil)

	if err != nil {
		t.Fatal(err)
	}

	defer tx.Rollback()

	if err := storePerformanceProfileV2(
		ctx, tx, job, result,
	); err != nil {
		t.Fatal(err)
	}

	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	candidate := inferenceCandidate{
		WorkerID:      workerID,
		GPUUUID:       gpu,
		Backend:       "Vulkan",
		RuntimeID:     runtimeID,
		DriverAPI:     int(protocol.VulkanAPIVersion12),
		DriverUUID:    driverUUID,
		DriverVersion: 123456,
	}

	lookup := func(
		c inferenceCandidate,
		modelID string,
		sequence uint64,
		contextTokens int,
		expected bool,
	) {

		t.Helper()

		tx, err := db.BeginTx(ctx, nil)

		if err != nil {
			t.Fatal(err)
		}

		defer tx.Rollback()

		profile, found, err := loadInferencePerformance(
			ctx,
			tx,
			c,
			modelID,
			sequence,
			contextTokens,
		)

		if err != nil || found != expected {
			t.Fatal("Profile lookup mismatch", found, err)
		}

		if found && profile.TokensPerSecond != 46.70 {
			t.Fatal("Incorrect stored performance")
		}
	}

	lookup(candidate, "test-model", 1, 1024, true)
	lookup(candidate, "test-model", 1, 2048, false)
	lookup(candidate, "test-model", 2, 1024, false)
	lookup(candidate, "other-model", 1, 1024, false)

	changed := candidate
	changed.DriverVersion++
	lookup(changed, "test-model", 1, 1024, false)

	changed = candidate
	changed.DriverAPI++
	lookup(changed, "test-model", 1, 1024, false)

	changed = candidate
	changed.RuntimeID = "different-runtime"
	lookup(changed, "test-model", 1, 1024, false)

	changed = candidate
	changed.Backend = "CUDA"
	lookup(changed, "test-model", 1, 1024, false)

	_, err = db.Exec(`
        UPDATE performance_profiles_v2
        SET measured_at = ?
    `, time.Now().Add(-performanceProfileTTL-time.Hour).Unix())

	if err != nil {
		t.Fatal(err)
	}

	lookup(candidate, "test-model", 1, 1024, false)

	t.Log("Exact profile identity verified")
	t.Log("Context isolation verified")
	t.Log("Catalog isolation verified")
	t.Log("Driver isolation verified")
	t.Log("Runtime isolation verified")
	t.Log("Profile expiration verified")
}
