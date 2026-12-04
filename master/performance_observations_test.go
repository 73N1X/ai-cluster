package main

import (
	"ai-cluster/protocol"
	"context"
	"strings"
	"testing"
	"time"
)

func TestPerformanceObservationStorage(t *testing.T) {

	setupJobTest(t)

	ctx := context.Background()

	workerID := strings.Repeat("a", 32)
	credential := strings.Repeat("b", 64)
	jobID := strings.Repeat("c", 64)

	insertJobTestNode(
		t, workerID, credential, "100.64.0.10",
	)

	now := time.Now()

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
		now.Unix(),
		now.Add(12*time.Minute).Unix(),
		"generic-model",
		1,
	)

	if err != nil {
		t.Fatal(err)
	}

	const mib uint64 = 1024 * 1024

	job := &protocol.Job{
		ID:              jobID,
		Type:            protocol.JobInference,
		Status:          protocol.JobCompleted,
		WorkerID:        workerID,
		TargetNodeID:    workerID,
		ModelID:         "generic-model",
		CatalogSequence: 1,
		CreatedAt:       now,
		ExpiresAt:       now.Add(12 * time.Minute),

		Inference: &protocol.InferenceRequest{
			ContextTokens: 8192,
			MaxTokens:     512,
			Prompt:        "Synthetic workload",
		},
	}

	result := &protocol.JobResult{
		JobID:  jobID,
		Status: protocol.JobCompleted,

		Inference: &protocol.InferenceResult{
			GPUUUID:              "GPU-11111111-1111-1111-1111-111111111111",
			RuntimeID:            "generic-runtime",
			ModelID:              "generic-model",
			ModelCatalogSequence: 1,

			CUDADriverAPI: 13000,

			ContextTokens:   8192,
			PromptTokens:    2048,
			GeneratedTokens: 256,

			PromptTokensPerSecond: 1024,
			TokensPerSecond:       128,

			StartupMS:    1000,
			GenerationMS: 2000,
			DurationMS:   5500,

			VRAMTotalBytes:      8192 * mib,
			VRAMFreeBeforeBytes: 7000 * mib,
			VRAMEstimatedBytes:  5000 * mib,

			CUDAModelBufferBytes:   3000 * mib,
			CUDAKVBufferBytes:      1000 * mib,
			CUDAComputeBufferBytes: 32 * mib,

			Text:         "Synthetic result",
			FinishReason: "stop",
		},
	}

	store := func() {

		t.Helper()

		tx, err := db.BeginTx(ctx, nil)

		if err != nil {
			t.Fatal(err)
		}

		defer tx.Rollback()

		if err := storePerformanceObservation(
			ctx, tx, job, result,
		); err != nil {
			t.Fatal(err)
		}

		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}

	count := func(expected int) {

		t.Helper()

		var actual int

		if err := db.QueryRow(`
            SELECT COUNT(*)
            FROM performance_observations
        `).Scan(&actual); err != nil {

			t.Fatal(err)
		}

		if actual != expected {
			t.Fatalf(
				"observations=%d expected=%d",
				actual, expected,
			)
		}
	}

	job.Inference.BenchmarkProfile =
		protocol.PerformanceBasicV1

	store()
	count(0)

	job.Inference.BenchmarkProfile = ""

	result.Status = protocol.JobFailed

	store()
	count(0)

	result.Status = protocol.JobCompleted

	job.Inference.ShardGPUUUIDs = []string{
		result.Inference.GPUUUID,
	}

	store()
	count(0)

	job.Inference.ShardGPUUUIDs = nil

	originalGPU := result.Inference.GPUUUID
	result.Inference.GPUUUID = ""

	store()
	count(0)

	result.Inference.GPUUUID = originalGPU

	store()
	count(1)

	// Duplicate result must not replace the original sample.

	result.Inference.TokensPerSecond = 999

	store()
	count(1)

	var backend string
	var speed float64
	var promptTokens int
	var contextTokens int

	err = db.QueryRow(`
        SELECT
            backend,
            tokens_per_second,
            prompt_tokens,
            context_tokens
        FROM performance_observations
        WHERE job_id = ?
    `, jobID).Scan(
		&backend,
		&speed,
		&promptTokens,
		&contextTokens,
	)

	if err != nil {
		t.Fatal(err)
	}

	if backend != "CUDA" ||
		speed != 128 ||
		promptTokens != 2048 ||
		contextTokens != 8192 {

		t.Fatal("stored observation mismatch")
	}

	if err := initPerformanceObservationStorage(); err != nil {
		t.Fatal(err)
	}

	count(1)

	t.Log("Benchmark isolation verified")
	t.Log("Failed result exclusion verified")
	t.Log("Multi-GPU exclusion verified")
	t.Log("Resource identity verified")
	t.Log("Observation persistence verified")
	t.Log("Duplicate observation protection verified")
	t.Log("Idempotent initialization verified")
}
