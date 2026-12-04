package main

import (
	"ai-cluster/protocol"
	"context"
	"database/sql"
	"strings"
	"time"
)

func initPerformanceStorageV2() error {

	tx, err := db.Begin()

	if err != nil {
		return err
	}

	defer tx.Rollback()

	_, err = tx.Exec(`
        CREATE TABLE IF NOT EXISTS performance_profiles_v2 (
            worker_id TEXT NOT NULL,
            gpu_uuid TEXT NOT NULL,
            backend TEXT NOT NULL,
            runtime_id TEXT NOT NULL,

            model_id TEXT NOT NULL,
            catalog_sequence INTEGER NOT NULL,

            driver_api INTEGER NOT NULL,
            driver_uuid TEXT NOT NULL,
            driver_version INTEGER NOT NULL,

            benchmark_profile TEXT NOT NULL,
            context_tokens INTEGER NOT NULL,

            job_id TEXT NOT NULL,

            prompt_tokens INTEGER NOT NULL,
            generated_tokens INTEGER NOT NULL,

            prompt_tokens_per_second REAL NOT NULL,
            tokens_per_second REAL NOT NULL,

            startup_ms INTEGER NOT NULL,
            generation_ms INTEGER NOT NULL,
            duration_ms INTEGER NOT NULL,

            vram_total_bytes INTEGER NOT NULL,
            vram_free_before_bytes INTEGER NOT NULL,
            vram_estimated_bytes INTEGER NOT NULL,

            model_buffer_bytes INTEGER NOT NULL,
            kv_buffer_bytes INTEGER,
            compute_buffer_bytes INTEGER,

            measured_at INTEGER NOT NULL,

            PRIMARY KEY (
                worker_id,
                gpu_uuid,
                backend,
                runtime_id,
                model_id,
                catalog_sequence,
                driver_api,
                driver_uuid,
                driver_version,
                benchmark_profile,
                context_tokens
            ),

            FOREIGN KEY(worker_id) REFERENCES nodes(id),
            FOREIGN KEY(job_id) REFERENCES jobs(id)
        )
    `)

	if err != nil {
		return err
	}

	_, err = tx.Exec(`
        INSERT OR IGNORE INTO performance_profiles_v2 (
            worker_id, gpu_uuid, backend, runtime_id,
            model_id, catalog_sequence,
            driver_api, driver_uuid, driver_version,
            benchmark_profile, context_tokens,
            job_id,
            prompt_tokens, generated_tokens,
            prompt_tokens_per_second, tokens_per_second,
            startup_ms, generation_ms, duration_ms,
            vram_total_bytes, vram_free_before_bytes,
            vram_estimated_bytes,
            model_buffer_bytes,
            kv_buffer_bytes,
            compute_buffer_bytes,
            measured_at
        )
        SELECT
            worker_id, lower(gpu_uuid), 'CUDA', runtime_id,
            model_id, catalog_sequence,
            cuda_driver_api, '', 0,
            benchmark_profile, context_tokens,
            job_id,
            prompt_tokens, generated_tokens,
            prompt_tokens_per_second, tokens_per_second,
            startup_ms, generation_ms, duration_ms,
            vram_total_bytes, vram_free_before_bytes,
            vram_estimated_bytes,
            cuda_model_buffer_bytes,
            cuda_kv_buffer_bytes,
            cuda_compute_buffer_bytes,
            measured_at
        FROM performance_profiles
    `)

	if err != nil {
		return err
	}

	return tx.Commit()
}

func storePerformanceProfileV2(
	ctx context.Context,
	tx *sql.Tx,
	job *protocol.Job,
	result *protocol.JobResult,
) error {

	if job.Type != protocol.JobInference ||
		job.Inference == nil ||
		job.Inference.BenchmarkProfile == "" ||
		result.Status != protocol.JobCompleted ||
		result.Inference == nil {

		return nil
	}

	output := result.Inference
	request := job.Inference

	backend := "CUDA"

	driverAPI := output.CUDADriverAPI
	driverUUID := ""
	driverVersion := uint32(0)

	modelBytes := output.CUDAModelBufferBytes
	kvBytes := output.CUDAKVBufferBytes
	computeBytes := output.CUDAComputeBufferBytes

	if output.Backend == "Vulkan" {

		backend = "Vulkan"

		driverAPI = int(output.VulkanAPIVersion)
		driverUUID = strings.ToLower(output.VulkanDriverUUID)
		driverVersion = output.VulkanDriverVersion

		modelBytes = output.VulkanModelBufferBytes
		kvBytes = output.VulkanKVBufferBytes
		computeBytes = output.VulkanComputeBufferBytes
	}

	_, err := tx.ExecContext(ctx, `
        INSERT INTO performance_profiles_v2 (
            worker_id, gpu_uuid, backend, runtime_id,
            model_id, catalog_sequence,
            driver_api, driver_uuid, driver_version,
            benchmark_profile, context_tokens,
            job_id,
            prompt_tokens, generated_tokens,
            prompt_tokens_per_second, tokens_per_second,
            startup_ms, generation_ms, duration_ms,
            vram_total_bytes, vram_free_before_bytes,
            vram_estimated_bytes,
            model_buffer_bytes,
            kv_buffer_bytes,
            compute_buffer_bytes,
            measured_at
        ) VALUES (
            ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?,
            ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?,
            ?, ?, ?, ?
        )
        ON CONFLICT (
            worker_id, gpu_uuid, backend, runtime_id,
            model_id, catalog_sequence,
            driver_api, driver_uuid, driver_version,
            benchmark_profile, context_tokens
        )
        DO UPDATE SET
            job_id = excluded.job_id,
            prompt_tokens = excluded.prompt_tokens,
            generated_tokens = excluded.generated_tokens,
            prompt_tokens_per_second =
                excluded.prompt_tokens_per_second,
            tokens_per_second = excluded.tokens_per_second,
            startup_ms = excluded.startup_ms,
            generation_ms = excluded.generation_ms,
            duration_ms = excluded.duration_ms,
            vram_total_bytes = excluded.vram_total_bytes,
            vram_free_before_bytes =
                excluded.vram_free_before_bytes,
            vram_estimated_bytes =
                excluded.vram_estimated_bytes,
            model_buffer_bytes =
                excluded.model_buffer_bytes,
            kv_buffer_bytes = excluded.kv_buffer_bytes,
            compute_buffer_bytes =
                excluded.compute_buffer_bytes,
            measured_at = excluded.measured_at
    `,
		job.WorkerID,
		strings.ToLower(output.GPUUUID),
		backend,
		output.RuntimeID,
		output.ModelID,
		job.CatalogSequence,
		driverAPI,
		driverUUID,
		driverVersion,
		request.BenchmarkProfile,
		output.ContextTokens,
		job.ID,
		output.PromptTokens,
		output.GeneratedTokens,
		output.PromptTokensPerSecond,
		output.TokensPerSecond,
		output.StartupMS,
		output.GenerationMS,
		output.DurationMS,
		output.VRAMTotalBytes,
		output.VRAMFreeBeforeBytes,
		output.VRAMEstimatedBytes,
		modelBytes,
		optionalPerformanceBytes(kvBytes),
		optionalPerformanceBytes(computeBytes),
		time.Now().Unix(),
	)

	return err
}
