package main

import (
	"ai-cluster/protocol"
	"context"
	"database/sql"
	"encoding/json"
	"log"
	"os"
	"strings"
	"time"
)

const performanceMaxConcurrent = 2

func automaticPerformanceEnabled() bool {
	return os.Getenv("CLUSTER_AUTO_PERFORMANCE") == "1" &&
		inferenceJobsEnabled()
}

func performanceDeviceMemoryReady(
	node *protocol.Node,
	device protocol.CUDADevice,
	model *protocol.ModelDistribution,
	contextTokens int,
) bool {

	if model.DownloadBytes <= 0 {
		return false
	}

	const mib uint64 = 1024 * 1024

	required := uint64(model.DownloadBytes) +
		768*mib +
		uint64(contextTokens)*128*1024

	if device.MemoryBytes < required {
		return false
	}

	for _, gpu := range node.GPUs {
		if !strings.EqualFold(gpu.UUID, device.UUID) ||
			!strings.EqualFold(gpu.Backend, "CUDA") {
			continue
		}

		if gpu.VRAMFreeMB == 0 ||
			gpu.VRAMFreeMB > gpu.VRAMTotalMB ||
			gpu.VRAMFreeMB > 16*1024*1024 {
			return false
		}

		return gpu.VRAMFreeMB*mib >= required
	}

	return false
}

func performanceProfileFresh(
	ctx context.Context,
	tx *sql.Tx,
	job *protocol.Job,
) (bool, error) {

	request := job.Inference

	var measured int64

	err := tx.QueryRowContext(ctx, `
        SELECT measured_at
        FROM performance_profiles
        WHERE worker_id = ?
        AND gpu_uuid = ?
        AND runtime_id = ?
        AND model_id = ?
        AND catalog_sequence = ?
        AND cuda_driver_api = ?
        AND benchmark_profile = ?
        AND context_tokens = ?
    `,
		job.WorkerID,
		strings.ToLower(request.GPUUUID),
		request.BenchmarkRuntimeID,
		job.ModelID,
		job.CatalogSequence,
		request.BenchmarkDriverAPI,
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

func performanceRetryAllowed(
	ctx context.Context,
	tx *sql.Tx,
	job *protocol.Job,
	requestJSON string,
) (bool, error) {

	rows, err := tx.QueryContext(ctx, `
        SELECT status, COALESCE(finished_at, expires_at)
        FROM jobs
        WHERE worker_id = ?
        AND type = 'inference'
        AND model_id = ?
        AND catalog_sequence = ?
        AND inference_request = ?
        AND status IN ('completed', 'failed', 'expired')
        ORDER BY COALESCE(finished_at, expires_at) DESC,
                 created_at DESC
        LIMIT 16
    `,
		job.WorkerID,
		job.ModelID,
		job.CatalogSequence,
		requestJSON,
	)

	if err != nil {
		return false, err
	}

	defer rows.Close()

	failures := 0
	var lastFinished int64

	for rows.Next() {
		var status string
		var finished int64

		if err := rows.Scan(&status, &finished); err != nil {
			return false, err
		}

		if lastFinished == 0 {
			lastFinished = finished
		}

		if status == "completed" {
			break
		}

		failures++
	}

	if err := rows.Err(); err != nil {
		return false, err
	}

	if lastFinished == 0 {
		return true, nil
	}

	delay := provisioningBackoff(failures)

	if delay < provisioningInitialBackoff {
		delay = provisioningInitialBackoff
	}

	return time.Since(
		time.Unix(lastFinished, 0),
	) >= delay, nil
}

func schedulePerformanceBenchmark(
	ctx context.Context,
	workerID string,
) (*protocol.Job, error) {

	if !automaticPerformanceEnabled() ||
		masterModelCatalog == nil {
		return nil, nil
	}

	modelID := automaticModelID()
	model := masterModelDistribution(modelID)

	if model == nil {
		return nil, nil
	}

	tx, err := db.BeginTx(ctx, nil)

	if err != nil {
		return nil, err
	}

	defer tx.Rollback()

	node, err := loadJobNode(ctx, tx, workerID)

	if err == sql.ErrNoRows {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	if time.Since(node.LastSeen) > NodeTimeout ||
		!inferenceNodeReady(node) ||
		node.Compute == nil ||
		node.Capabilities == nil ||
		!node.Capabilities.GPUSelection {
		return nil, nil
	}

	var globalActive int

	err = tx.QueryRowContext(ctx, `
        SELECT COUNT(*)
        FROM jobs j
        JOIN nodes n ON n.id = j.worker_id
        WHERE j.type = 'inference'
        AND j.status IN ('queued', 'dispatched', 'running')
        AND n.revoked = 0
        AND n.last_seen >= ?
        AND CASE
            WHEN json_valid(j.inference_request)
            THEN COALESCE(
                json_extract(
                    j.inference_request,
                    '$.benchmark_profile'
                ), ''
            )
            ELSE ''
        END != ''
    `,
		time.Now().Add(-NodeTimeout).Unix(),
	).Scan(&globalActive)

	if err != nil {
		return nil, err
	}

	if globalActive >= performanceMaxConcurrent {
		return nil, nil
	}

	var workerActive int

	err = tx.QueryRowContext(ctx, `
        SELECT COUNT(*)
        FROM jobs
        WHERE status IN ('queued', 'dispatched', 'running')
        AND (worker_id = ? OR target_node_id = ?)
    `, workerID, workerID).Scan(&workerActive)

	if err != nil {
		return nil, err
	}

	if workerActive != 0 {
		return nil, nil
	}

	runtime := masterRuntimeDistribution(
		node.Compute.RuntimeID,
	)

	if runtime == nil {
		return nil, nil
	}

	for _, device := range node.Compute.CUDADevices {

		if device.ComputeMajor < runtime.MinComputeMajor ||
			node.Compute.CUDADriverAPI < runtime.MinCUDADriverAPI {
			continue
		}

		if device.ComputeMajor >= 12 &&
			runtime.CUDAToolkit < 12080 {
			continue
		}

		request, ok := protocol.PerformanceBenchmarkRequest(
			protocol.PerformanceBasicV1,
			strings.ToLower(device.UUID),
			node.Compute.RuntimeID,
			node.Compute.CUDADriverAPI,
		)

		if !ok {
			continue
		}

		if !performanceDeviceMemoryReady(
			node,
			device,
			model,
			request.ContextTokens,
		) {
			continue
		}

		now := time.Now().UTC().Truncate(time.Second)

		job := protocol.Job{
			Type:   protocol.JobInference,
			Status: protocol.JobQueued,

			WorkerID:     workerID,
			TargetNodeID: workerID,

			ModelID:         modelID,
			CatalogSequence: masterModelCatalog.Sequence,

			Inference: request,

			CreatedAt: now,
			ExpiresAt: now.Add(12 * time.Minute),
		}

		if !inferenceJobCompatible(node, &job) {
			continue
		}

		fresh, err := performanceProfileFresh(
			ctx, tx, &job,
		)

		if err != nil {
			return nil, err
		}

		if fresh {
			continue
		}

		payload, err := json.Marshal(request)

		if err != nil {
			return nil, err
		}

		allowed, err := performanceRetryAllowed(
			ctx, tx, &job, string(payload),
		)

		if err != nil {
			return nil, err
		}

		if !allowed {
			continue
		}

		job.ID, err = generateSecret()

		if err != nil {
			return nil, err
		}

		_, err = tx.ExecContext(ctx, `
            INSERT INTO jobs (
                id, type, status, worker_id,
                target_node_id, created_at, expires_at,
                model_id, catalog_sequence,
                inference_request
            ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
        `,
			job.ID,
			job.Type,
			job.Status,
			job.WorkerID,
			job.TargetNodeID,
			job.CreatedAt.Unix(),
			job.ExpiresAt.Unix(),
			job.ModelID,
			job.CatalogSequence,
			string(payload),
		)

		if err != nil {
			return nil, err
		}

		if err := tx.Commit(); err != nil {
			return nil, err
		}

		log.Printf(
			"Automatic performance benchmark queued: worker=%s | gpu=%s | profile=%s | job=%s",
			node.Hostname,
			request.GPUUUID,
			request.BenchmarkProfile,
			job.ID,
		)

		return &job, nil
	}

	return nil, nil
}
