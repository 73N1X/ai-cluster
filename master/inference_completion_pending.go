package main

import (
	"ai-cluster/protocol"
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"
)

type recentInferenceCompletion struct {
	WorkerID string
	Request  protocol.InferenceRequest
	Result   protocol.JobResult
}

// This function only authorizes reevaluation.
// It never authorizes execution or bypasses reservations.
func inferenceCompletionPending(
	ctx context.Context,
	tx *sql.Tx,
	modelID string,
	sequence uint64,
	request *protocol.InferenceRequest,
	now time.Time,
) (bool, error) {

	model := masterModelDistribution(modelID)

	if request == nil ||
		model == nil ||
		request.BenchmarkProfile != "" {

		return false, nil
	}

	rows, err := tx.QueryContext(ctx, `
        SELECT j.worker_id,
               j.inference_request,
               j.result
        FROM jobs j
        JOIN nodes n ON n.id = j.worker_id
        WHERE j.type = 'inference'
          AND j.status = 'completed'
          AND j.model_id = ?
          AND j.catalog_sequence = ?
          AND j.worker_id = j.target_node_id
          AND j.finished_at >= ?
          AND j.finished_at <= ?
          AND n.revoked = 0
          AND n.last_seen >= ?
        ORDER BY j.finished_at DESC
        LIMIT 64
    `,
		modelID,
		sequence,
		now.Add(-inferenceAvailabilityWait).Unix(),
		now.Unix(),
		now.Add(-NodeTimeout).Unix(),
	)

	if err != nil {
		return false, err
	}

	var completions []recentInferenceCompletion

	for rows.Next() {

		var item recentInferenceCompletion
		var rawRequest, rawResult string

		if err := rows.Scan(
			&item.WorkerID,
			&rawRequest,
			&rawResult,
		); err != nil {

			rows.Close()
			return false, err
		}

		if json.Unmarshal(
			[]byte(rawRequest),
			&item.Request,
		) != nil ||

			json.Unmarshal(
				[]byte(rawResult),
				&item.Result,
			) != nil {

			continue
		}

		if item.Request.BenchmarkProfile != "" ||
			len(item.Request.ShardGPUUUIDs) != 0 ||
			item.Request.ShardPlan != nil ||
			item.Request.ContextTokens != request.ContextTokens ||
			item.Request.GPUUUID == "" ||
			item.Result.Status != protocol.JobCompleted ||
			item.Result.Inference == nil ||
			item.Result.Inference.ModelID != modelID {

			continue
		}

		completions = append(completions, item)
	}

	err = rows.Err()
	rows.Close()

	if err != nil {
		return false, err
	}

	for _, item := range completions {

		if err := ctx.Err(); err != nil {
			return false, err
		}

		node, err := loadJobNode(
			ctx, tx, item.WorkerID,
		)

		if err == sql.ErrNoRows {
			continue
		}

		if err != nil {
			return false, err
		}

		if node == nil ||
			node.LastSeen.IsZero() ||
			node.LastSeen.After(now) ||
			now.Sub(node.LastSeen) > NodeTimeout {

			continue
		}

		required, err := estimateWorkerInferenceMemory(
			node,
			model,
			request.ContextTokens,
		)

		if err != nil {
			continue
		}

		// Inspect structurally compatible candidates
		// even if their reported free memory is too low.
		// These candidates are never dispatched here.

		candidates := discoverInferenceCandidatesWithPolicy(
			node,
			model,
			sequence,
			request,
			now,
			true,
		)

		backend := item.Request.Backend

		if backend == "" {
			backend = "CUDA"
		}

		for _, candidate := range candidates {

			if candidate.Resident ||
				candidate.FreeBytes >= required ||
				candidate.Backend != backend ||
				candidate.RuntimeID != item.Result.Inference.RuntimeID ||
				!strings.EqualFold(
					candidate.GPUUUID,
					item.Request.GPUUUID,
				) {

				continue
			}

			selected := inferenceCandidateRequest(
				candidate, request,
			)

			resource := inferenceGPUReservation(
				node, selected,
			)

			available, err := gpuReservationAvailable(
				ctx,
				tx,
				node.ID,
				resource,
			)

			if err != nil {
				return false, err
			}

			if available {
				return true, nil
			}
		}
	}

	return false, nil
}
