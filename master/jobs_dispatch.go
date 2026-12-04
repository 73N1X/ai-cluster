package main

import (
	"ai-cluster/protocol"
	"context"
	"database/sql"
	"errors"
	"time"
)

func dispatchJob(
	ctx context.Context,
	node protocol.Node,
	credentialHash string,
) (*protocol.Job, error) {

	if !benchmarkNodeReady(&node, true) &&
		!runtimeNodeReady(&node) &&
		!modelNodeReady(&node) &&
		!inferenceNodeReady(&node) {
		return nil, nil
	}

	if err := expireJobs(ctx); err != nil {
		return nil, err
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}

	defer tx.Rollback()

	distributed, handled, err :=
		dispatchDistributedInference(
			ctx, tx, &node, credentialHash,
		)

	if err != nil {
		return nil, err
	}

	if handled {

		if err := tx.Commit(); err != nil {
			return nil, err
		}

		return distributed, nil
	}

	now := time.Now().Unix()

	job, err := scanJob(tx.QueryRowContext(ctx, `
        SELECT j.id, j.type, j.status, j.worker_id,
               j.target_node_id, j.created_at, j.expires_at,
 j.runtime_id, j.catalog_sequence, j.model_id
        FROM jobs j
        JOIN nodes n ON n.id = j.worker_id
        WHERE j.worker_id = ?
        AND n.credential_hash = ?
        AND n.revoked = 0
        AND j.status IN ('queued', 'dispatched')
        AND j.cancel_requested = 0
        AND j.expires_at > ?
        ORDER BY
            CASE
                WHEN j.status = 'dispatched' THEN 0

                WHEN j.type = 'inference' THEN
                    CASE
                        WHEN json_valid(j.inference_request)
                        THEN CASE
                            WHEN COALESCE(
                                json_extract(
                                    j.inference_request,
                                    '$.benchmark_profile'
                                ), ''
                            ) = ''
                            THEN 1
                            ELSE 3
                        END
                        ELSE 1
                    END

                ELSE 2
            END,
            j.created_at ASC,
            j.id ASC
        LIMIT 1
    `, node.ID, credentialHash, now))

	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	if err := loadJobGPUReservation(
		ctx, tx, job,
	); err != nil {
		return nil, err
	}

	if job.GPUResourceID != "" &&
		job.Type != protocol.JobInference {

		return nil, errors.New(
			"unexpected GPU resource reservation",
		)
	}

	switch job.Type {

	case protocol.JobBenchmark:
		if !benchmarkNodeReady(&node, true) ||
			time.Until(job.ExpiresAt) < 140*time.Second {
			return nil, nil
		}

		target, err := loadJobNode(
			ctx, tx, job.TargetNodeID,
		)

		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}

		if err != nil {
			return nil, err
		}

		if !benchmarkNodeReady(target, false) {
			return nil, nil
		}

	case protocol.JobRuntimeProvision:
		if job.TargetNodeID != node.ID ||
			!runtimeJobCompatible(
				&node,
				job.RuntimeID,
				job.CatalogSequence,
			) ||
			time.Until(job.ExpiresAt) < 2*time.Minute {
			return nil, nil
		}

	case protocol.JobModelProvision:
		if job.TargetNodeID != node.ID ||
			job.RuntimeID != "" ||
			!modelJobCompatible(
				&node,
				job.ModelID,
				job.CatalogSequence,
			) ||
			time.Until(job.ExpiresAt) < 2*time.Minute {
			return nil, nil
		}

	case protocol.JobInference:

		if err := loadInferenceRequest(
			ctx, tx, job,
		); err != nil {
			return nil, err
		}

		if job.Inference.Stream &&
			findInferenceStream(job.ID) == nil {

			_, err := tx.ExecContext(ctx, `
            UPDATE jobs
            SET cancel_requested = 1,
                finished_at = CASE
                    WHEN status = 'queued' THEN ?
                    ELSE finished_at
                END,
                status = CASE
                    WHEN status = 'queued' THEN 'failed'
                    ELSE status
                END
            WHERE id = ?
            AND status IN ('queued', 'dispatched')
        `, now, job.ID)

			if err != nil {
				return nil, err
			}

			if err := tx.Commit(); err != nil {
				return nil, err
			}

			return nil, nil
		}

		if len(job.Inference.ShardGPUUUIDs) != 0 {

			if !shardedInferenceJobCompatible(
				&node, job,
			) {

				return nil, nil
			}

			if err := verifyInferenceShardReservations(
				ctx, tx, job,
			); err != nil {

				return nil, err
			}

			if time.Until(job.ExpiresAt) < 2*time.Minute {
				return nil, nil
			}

		} else {

			if job.Inference.ShardPlan != nil {

				return nil, errors.New(
					"unexpected shard plan",
				)
			}

			resources, err := loadReservedGPUResources(
				ctx,
				tx,
				job.ID,
				job.GPUResourceID,
			)

			if err != nil {
				return nil, err
			}

			if len(resources) > 1 {

				return nil, errors.New(
					"unexpected GPU group reservation",
				)
			}

			if job.GPUResourceID != "" {

				if !workerSupportsGPUReservations(&node) {
					return nil, nil
				}

				current := inferenceGPUReservation(
					&node,
					job.Inference,
				)

				if current != job.GPUResourceID {
					return nil, nil
				}
			}

			if !inferenceJobCompatible(&node, job) ||
				time.Until(job.ExpiresAt) < 2*time.Minute {
				return nil, nil
			}

		}

	default:
		return nil, nil
	}

	_, err = tx.ExecContext(ctx, `
        UPDATE jobs
        SET status = 'dispatched'
        WHERE id = ?
        AND status IN ('queued', 'dispatched')
        AND cancel_requested = 0
    `, job.ID)

	if err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	job.Status = protocol.JobDispatched

	return job, nil
}
