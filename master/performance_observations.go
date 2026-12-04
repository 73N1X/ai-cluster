package main

import (
	"ai-cluster/protocol"
	"context"
	"database/sql"
	"strings"
	"time"
)

func initPerformanceObservationStorage() error {

	_, err := db.Exec(`
        CREATE TABLE IF NOT EXISTS performance_observations (
            job_id TEXT PRIMARY KEY,

            worker_id TEXT NOT NULL,
            gpu_uuid TEXT NOT NULL,
            backend TEXT NOT NULL,
            runtime_id TEXT NOT NULL,

            model_id TEXT NOT NULL,
            catalog_sequence INTEGER NOT NULL,

            driver_api INTEGER NOT NULL,
            driver_uuid TEXT NOT NULL,
            driver_version INTEGER NOT NULL,

            context_tokens INTEGER NOT NULL,
            prompt_tokens INTEGER NOT NULL,
            generated_tokens INTEGER NOT NULL,
            requested_max_tokens INTEGER NOT NULL,

            prompt_tokens_per_second REAL NOT NULL,
            tokens_per_second REAL NOT NULL,

            startup_ms INTEGER NOT NULL,
            generation_ms INTEGER NOT NULL,
            duration_ms INTEGER NOT NULL,

            engine_reused INTEGER NOT NULL,
            streaming INTEGER NOT NULL,

            vram_total_bytes INTEGER NOT NULL,
            vram_free_before_bytes INTEGER NOT NULL,
            vram_estimated_bytes INTEGER NOT NULL,

            model_buffer_bytes INTEGER NOT NULL,
            kv_buffer_bytes INTEGER,
            compute_buffer_bytes INTEGER,

            finish_reason TEXT NOT NULL,
            measured_at INTEGER NOT NULL,

            FOREIGN KEY(job_id) REFERENCES jobs(id),
            FOREIGN KEY(worker_id) REFERENCES nodes(id)
        )
    `)

	if err != nil {
		return err
	}

	_, err = db.Exec(`
        CREATE INDEX IF NOT EXISTS
            performance_observations_lookup
        ON performance_observations (
            worker_id,
            gpu_uuid,
            backend,
            runtime_id,
            model_id,
            catalog_sequence,
            driver_api,
            driver_uuid,
            driver_version,
            context_tokens,
            measured_at DESC
        )
    `)

	if err != nil {
		return err
	}

	_, err = db.Exec(`
		CREATE INDEX IF NOT EXISTS
			performance_observations_retention
		ON performance_observations (
			measured_at, job_id
		)
	`)

	return err
}

func storePerformanceObservation(
	ctx context.Context,
	tx *sql.Tx,
	job *protocol.Job,
	result *protocol.JobResult,
) error {

	if job == nil ||
		result == nil ||
		job.Type != protocol.JobInference ||
		job.Inference == nil ||
		result.Status != protocol.JobCompleted ||
		result.Inference == nil {

		return nil
	}

	request := job.Inference
	output := result.Inference

	// Controlled benchmarks have their own storage.
	// Multi-GPU execution requires separate attribution.

	if request.BenchmarkProfile != "" ||
		job.Distributed != nil ||
		output.Distributed != nil ||
		len(request.ShardGPUUUIDs) != 0 ||
		output.ShardPlan != nil ||
		len(output.ShardMeasurements) != 0 {

		return nil
	}

	// Do not learn from incomplete resource identities.

	if job.ID != result.JobID ||
		job.WorkerID == "" ||
		output.GPUUUID == "" ||
		output.RuntimeID == "" ||
		output.ModelID != job.ModelID ||
		output.ModelCatalogSequence == 0 ||
		output.ModelCatalogSequence != job.CatalogSequence ||
		output.ContextTokens != request.ContextTokens {

		return nil
	}

	if output.PromptTokens <= 0 ||
		output.GeneratedTokens <= 0 ||
		output.GenerationMS <= 0 ||
		output.DurationMS <= 0 ||
		output.StartupMS < 0 ||
		!validInferenceResultMetric(output.PromptTokensPerSecond) ||
		!validInferenceResultMetric(output.TokensPerSecond) ||
		output.PromptTokensPerSecond <= 0 ||
		output.TokensPerSecond <= 0 {

		return nil
	}

	backend := output.Backend

	if backend == "" {
		backend = "CUDA"
	}

	var driverAPI int
	var driverUUID string
	var driverVersion uint32

	var modelBytes uint64
	var kvBytes uint64
	var computeBytes uint64

	switch backend {

	case "CUDA":

		driverAPI = output.CUDADriverAPI

		modelBytes = output.CUDAModelBufferBytes
		kvBytes = output.CUDAKVBufferBytes
		computeBytes = output.CUDAComputeBufferBytes

	case "Vulkan":

		driverAPI = int(output.VulkanAPIVersion)
		driverUUID = strings.ToLower(output.VulkanDriverUUID)
		driverVersion = output.VulkanDriverVersion

		modelBytes = output.VulkanModelBufferBytes
		kvBytes = output.VulkanKVBufferBytes
		computeBytes = output.VulkanComputeBufferBytes

		if driverUUID == "" {
			return nil
		}

	default:
		return nil
	}

	if driverAPI <= 0 ||
		modelBytes == 0 ||
		output.VRAMTotalBytes == 0 ||
		output.VRAMEstimatedBytes == 0 {

		return nil
	}

	_, err := tx.ExecContext(ctx, `
        INSERT INTO performance_observations (
            job_id,
            worker_id, gpu_uuid, backend, runtime_id,
            model_id, catalog_sequence,
            driver_api, driver_uuid, driver_version,
            context_tokens, prompt_tokens,
            generated_tokens, requested_max_tokens,
            prompt_tokens_per_second, tokens_per_second,
            startup_ms, generation_ms, duration_ms,
            engine_reused, streaming,
            vram_total_bytes, vram_free_before_bytes,
            vram_estimated_bytes,
            model_buffer_bytes, kv_buffer_bytes,
            compute_buffer_bytes,
            finish_reason, measured_at
        ) VALUES (
            ?,
            ?, ?, ?, ?,
            ?, ?,
            ?, ?, ?,
            ?, ?,
            ?, ?,
            ?, ?,
            ?, ?, ?,
            ?, ?,
            ?, ?, ?,
            ?, ?, ?,
            ?, ?
        )
        ON CONFLICT(job_id) DO NOTHING
    `,
		job.ID,
		job.WorkerID,
		strings.ToLower(output.GPUUUID),
		backend,
		output.RuntimeID,
		output.ModelID,
		job.CatalogSequence,
		driverAPI,
		driverUUID,
		driverVersion,
		output.ContextTokens,
		output.PromptTokens,
		output.GeneratedTokens,
		request.MaxTokens,
		output.PromptTokensPerSecond,
		output.TokensPerSecond,
		output.StartupMS,
		output.GenerationMS,
		output.DurationMS,
		output.EngineReused,
		request.Stream,
		output.VRAMTotalBytes,
		output.VRAMFreeBeforeBytes,
		output.VRAMEstimatedBytes,
		modelBytes,
		optionalPerformanceBytes(kvBytes),
		optionalPerformanceBytes(computeBytes),
		output.FinishReason,
		time.Now().Unix(),
	)

	if err != nil {
		return err
	}

	_, err = prunePerformanceObservations(
		ctx, tx, time.Now(),
	)

	return err
}
