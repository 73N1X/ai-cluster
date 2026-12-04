package main

import (
	"ai-cluster/protocol"
	"context"
	"database/sql"
	"strings"
	"time"
)

const performanceProfileTTL = 24 * time.Hour

func initPerformanceStorage() error {
	_, err := db.Exec(`
        CREATE TABLE IF NOT EXISTS performance_profiles (
            worker_id TEXT NOT NULL,
            gpu_uuid TEXT NOT NULL,
            runtime_id TEXT NOT NULL,
            model_id TEXT NOT NULL,
            catalog_sequence INTEGER NOT NULL,
            cuda_driver_api INTEGER NOT NULL,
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

            cuda_model_buffer_bytes INTEGER NOT NULL,
            cuda_kv_buffer_bytes INTEGER,
            cuda_compute_buffer_bytes INTEGER,

            measured_at INTEGER NOT NULL,

            PRIMARY KEY (
                worker_id,
                gpu_uuid,
                runtime_id,
                model_id,
                catalog_sequence,
                cuda_driver_api,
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

	return initPerformanceStorageV2()
}

func optionalPerformanceBytes(value uint64) any {
	if value == 0 {
		return nil
	}

	return value
}

func storePerformanceProfile(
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

	if err := storePerformanceProfileV2(
		ctx, tx, job, result,
	); err != nil {
		return err
	}

	// Vulkan is stored exclusively in the generic schema.
	// CUDA retains legacy storage for compatibility.
	if result.Inference.Backend == "Vulkan" {
		return nil
	}

	output := result.Inference
	request := job.Inference

	_, err := tx.ExecContext(ctx, `
        INSERT INTO performance_profiles (
            worker_id, gpu_uuid, runtime_id,
            model_id, catalog_sequence, cuda_driver_api,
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
        ) VALUES (
            ?, ?, ?, ?, ?, ?, ?, ?,
            ?, ?, ?, ?, ?, ?, ?, ?,
            ?, ?, ?, ?, ?, ?, ?
        )
        ON CONFLICT (
            worker_id, gpu_uuid, runtime_id,
            model_id, catalog_sequence,
            cuda_driver_api, benchmark_profile,
            context_tokens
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
            cuda_model_buffer_bytes =
                excluded.cuda_model_buffer_bytes,
            cuda_kv_buffer_bytes =
                excluded.cuda_kv_buffer_bytes,
            cuda_compute_buffer_bytes =
                excluded.cuda_compute_buffer_bytes,
            measured_at = excluded.measured_at
    `,
		job.WorkerID,
		strings.ToLower(output.GPUUUID),
		output.RuntimeID,
		output.ModelID,
		job.CatalogSequence,
		output.CUDADriverAPI,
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
		output.CUDAModelBufferBytes,
		optionalPerformanceBytes(output.CUDAKVBufferBytes),
		optionalPerformanceBytes(output.CUDAComputeBufferBytes),
		time.Now().Unix(),
	)

	return err
}
