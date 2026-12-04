package main

import (
	"ai-cluster/protocol"
	"context"
	"database/sql"
	"sync/atomic"
	"time"
)

const (
	performanceAdmissionWait     = 30 * time.Second
	performanceAdmissionInterval = 500 * time.Millisecond

	performanceAdmissionPending = "waiting for performance benchmark release"
)

var foregroundAdmissionWaiters atomic.Int64

func admitInferenceJob(
	ctx context.Context,
	request inferenceAdmissionRequest,
) (*protocol.Job, *inferenceAdmissionError) {

	if request.WorkerID != "auto" ||
		request.Inference == nil ||
		request.Inference.BenchmarkProfile != "" {

		return admitInferenceJobOnce(ctx, request)
	}

	foregroundAdmissionWaiters.Add(1)
	defer foregroundAdmissionWaiters.Add(-1)

	deadline := time.Now().Add(
		performanceAdmissionWait,
	)

	var availabilityDeadline time.Time

	for {

		if ctx.Err() != nil {
			return nil, newInferenceAdmissionError(
				408, "inference admission cancelled",
			)
		}

		job, admissionErr :=
			admitInferenceJobOnce(ctx, request)

		if admissionErr == nil {
			return job, nil
		}

		now := time.Now()

		if admissionErr.Status == 409 &&
			admissionErr.Retryable &&
			admissionErr.Message == inferenceNoEligibleWorker &&
			availabilityDeadline.IsZero() {

			availabilityDeadline = now.Add(
				inferenceAvailabilityWait,
			)
		}

		delay, terminalErr := inferenceAdmissionRetryDelay(
			admissionErr,
			now,
			deadline,
			availabilityDeadline,
		)

		if terminalErr != nil {
			return nil, terminalErr
		}

		timer := time.NewTimer(delay)

		select {
		case <-ctx.Done():
			timer.Stop()

			return nil, newInferenceAdmissionError(
				408, "inference admission cancelled",
			)

		case <-timer.C:
		}
	}
}

type blockingPerformanceJob struct {
	ID              string
	WorkerID        string
	Status          string
	CancelRequested bool
}

func preemptBlockingPerformance(
	ctx context.Context,
	tx *sql.Tx,
	modelID string,
	sequence uint64,
	request *protocol.InferenceRequest,
) (bool, error) {

	model := masterModelDistribution(modelID)

	if model == nil ||
		request == nil ||
		request.BenchmarkProfile != "" {

		return false, nil
	}

	now := time.Now()

	rows, err := tx.QueryContext(ctx, `
        SELECT
            j.id,
            j.worker_id,
            j.status,
            j.cancel_requested

        FROM jobs j
        JOIN nodes n ON n.id = j.worker_id

        WHERE j.type = 'inference'
        AND j.status IN ('queued', 'dispatched', 'running')
        AND j.worker_id = j.target_node_id
        AND j.gpu_resource_id = ''
        AND j.expires_at > ?
        AND n.revoked = 0
        AND n.last_seen >= ?

        AND (`+performanceBenchmarkSQL+`)

        ORDER BY
            j.cancel_requested DESC,
            CASE j.status
                WHEN 'queued' THEN 0
                WHEN 'running' THEN 1
                ELSE 2
            END,
            j.created_at,
            j.id
    `,
		now.Unix(),
		now.Add(-NodeTimeout).Unix(),
	)

	if err != nil {
		return false, err
	}

	blocked := make([]blockingPerformanceJob, 0)

	for rows.Next() {

		var job blockingPerformanceJob

		if err := rows.Scan(
			&job.ID,
			&job.WorkerID,
			&job.Status,
			&job.CancelRequested,
		); err != nil {

			rows.Close()
			return false, err
		}

		blocked = append(blocked, job)
	}

	err = rows.Err()
	rows.Close()

	if err != nil {
		return false, err
	}

	for _, job := range blocked {

		node, err := loadJobNode(
			ctx, tx, job.WorkerID,
		)

		if err == sql.ErrNoRows {
			continue
		}

		if err != nil {
			return false, err
		}

		candidates := discoverInferenceCandidatesWithPolicy(
			node,
			model,
			sequence,
			request,
			now,
			true,
		)

		if len(candidates) == 0 {
			continue
		}

		if job.CancelRequested {
			return true, nil
		}

		// Do not cancel a dispatched job before the
		// Worker has acknowledged its execution.
		if job.Status == "dispatched" {
			return true, nil
		}

		if job.Status == "running" {

			// Only updated Workers support cancellation
			// of non-streaming performance workloads.
			if node.Capabilities == nil ||
				!node.Capabilities.BenchmarkCancellation ||
				!masterControlConnected(node.ID) {

				continue
			}
		}

		changed, err := requestPerformancePreemption(
			ctx,
			tx,
			job.WorkerID,
			job.ID,
		)

		if err != nil {
			return false, err
		}

		if changed {
			return true, nil
		}
	}

	return false, nil
}
