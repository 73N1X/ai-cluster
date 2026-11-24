package main

import (
	"ai-cluster/protocol"
	"context"
	"strings"
	"testing"
	"time"
)

func TestVulkanPerformanceStorageV2(t *testing.T) {

	setupJobTest(t)

	ctx := context.Background()

	const gpu = "GPU-11111111-1111-1111-1111-111111111111"
	const driver = "7bae5eb392a1529290f25ac28b6be181"
	const runtime = "llama-b12674-vulkan-win-amd64"
	const mib uint64 = 1024 * 1024

	workerID := strings.Repeat("a", 32)
	credential := strings.Repeat("b", 64)

	insertJobTestNode(
		t, workerID, credential, "100.64.0.10",
	)

	request, ok := protocol.PerformanceVulkanBenchmarkRequest(
		protocol.PerformanceBasicV1,
		gpu,
		runtime,
		protocol.VulkanAPIVersion12,
		driver,
		123456,
	)

	if !ok {
		t.Fatal("Vulkan benchmark construction failed")
	}

	job := &protocol.Job{
		ID:              strings.Repeat("c", 64),
		Type:            protocol.JobInference,
		Status:          protocol.JobCompleted,
		WorkerID:        workerID,
		TargetNodeID:    workerID,
		ModelID:         "test-model",
		CatalogSequence: 1,
		Inference:       request,
	}

	now := time.Now().Unix()

	_, err := db.Exec(`
        INSERT INTO jobs (
            id, type, status, worker_id,
            target_node_id, created_at, expires_at,
            model_id, catalog_sequence
        ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
    `,
		job.ID,
		job.Type,
		job.Status,
		workerID,
		workerID,
		now,
		now+720,
		job.ModelID,
		job.CatalogSequence,
	)

	if err != nil {
		t.Fatal(err)
	}

	result := &protocol.JobResult{
		JobID:  job.ID,
		Status: protocol.JobCompleted,

		Inference: &protocol.InferenceResult{
			Backend:              "Vulkan",
			GPUUUID:              gpu,
			RuntimeID:            runtime,
			ModelID:              job.ModelID,
			ModelCatalogSequence: 1,

			VulkanAPIVersion:    protocol.VulkanAPIVersion12,
			VulkanDriverUUID:    driver,
			VulkanDriverVersion: 123456,

			ContextTokens:   1024,
			PromptTokens:    72,
			GeneratedTokens: 256,

			PromptTokensPerSecond: 750,
			TokensPerSecond:       48,

			StartupMS:    3000,
			GenerationMS: 5300,
			DurationMS:   11000,

			VRAMTotalBytes:      8192 * mib,
			VRAMFreeBeforeBytes: 7000 * mib,
			VRAMEstimatedBytes:  5500 * mib,

			VulkanModelBufferBytes:   4168 * mib,
			VulkanKVBufferBytes:      56 * mib,
			VulkanComputeBufferBytes: 35 * mib,
		},
	}

	store := func() {

		t.Helper()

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
	}

	store()

	// Repeated storage must update the same profile.
	result.Inference.TokensPerSecond = 49

	store()

	var count int
	var speed float64
	var modelBytes uint64

	err = db.QueryRow(`
        SELECT COUNT(*),
               MAX(tokens_per_second),
               MAX(model_buffer_bytes)
        FROM performance_profiles_v2
        WHERE backend = 'Vulkan'
    `).Scan(&count, &speed, &modelBytes)

	if err != nil ||
		count != 1 ||
		speed != 49 ||
		modelBytes != 4168*mib {

		t.Fatal("Vulkan profile storage mismatch", err)
	}

	fresh := func(expected bool) {

		t.Helper()

		tx, err := db.BeginTx(ctx, nil)

		if err != nil {
			t.Fatal(err)
		}

		defer tx.Rollback()

		valid, err := performanceVulkanProfileFresh(
			ctx, tx, job,
		)

		if err != nil || valid != expected {
			t.Fatal("Unexpected profile freshness", valid, err)
		}
	}

	fresh(true)

	request.BenchmarkVulkanDriverVersion++

	fresh(false)

	request.BenchmarkVulkanDriverVersion--

	fresh(true)

	_, err = db.Exec(`
        UPDATE performance_profiles_v2
        SET measured_at = ?
        WHERE backend = 'Vulkan'
    `, time.Now().Add(-25*time.Hour).Unix())

	if err != nil {
		t.Fatal(err)
	}

	fresh(false)

	t.Log("Vulkan profile storage verified")
	t.Log("Idempotent profile update verified")
	t.Log("Driver version isolation verified")
	t.Log("Profile expiration verified")
}
