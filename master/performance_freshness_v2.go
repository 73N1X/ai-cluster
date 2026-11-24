package main

import (
	"ai-cluster/protocol"
	"context"
	"database/sql"
	"strings"
	"time"
)

func performanceVulkanProfileFresh(
	ctx context.Context,
	tx *sql.Tx,
	job *protocol.Job,
) (bool, error) {

	request := job.Inference

	var measured int64

	err := tx.QueryRowContext(ctx, `
        SELECT measured_at
        FROM performance_profiles_v2
        WHERE worker_id = ?
        AND gpu_uuid = ?
        AND backend = ?
        AND runtime_id = ?
        AND model_id = ?
        AND catalog_sequence = ?
        AND driver_api = ?
        AND driver_uuid = ?
        AND driver_version = ?
        AND benchmark_profile = ?
        AND context_tokens = ?
    `,
		job.WorkerID,
		strings.ToLower(request.GPUUUID),
		"Vulkan",
		request.BenchmarkRuntimeID,
		job.ModelID,
		job.CatalogSequence,
		request.BenchmarkDriverAPI,
		strings.ToLower(request.BenchmarkVulkanDriverUUID),
		request.BenchmarkVulkanDriverVersion,
		request.BenchmarkProfile,
		request.ContextTokens,
	).Scan(&measured)

	if err == sql.ErrNoRows {
		return false, nil
	}

	if err != nil {
		return false, err
	}

	now := time.Now()
	timestamp := time.Unix(measured, 0)

	return !timestamp.After(now) &&
		now.Sub(timestamp) < performanceProfileTTL, nil
}
