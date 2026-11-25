package main

import (
	"ai-cluster/protocol"
	"context"
	"database/sql"
	"log"
	"time"
)

func modelProvisioningRetryAllowed(
	ctx context.Context,
	tx *sql.Tx,
	workerID string,
	modelID string,
	sequence uint64,
) (bool, error) {
	rows, err := tx.QueryContext(ctx, `
        SELECT status, COALESCE(finished_at, expires_at)
        FROM jobs
        WHERE worker_id = ?
        AND type = 'model_provision'
        AND model_id = ?
        AND catalog_sequence = ?
        AND status IN ('completed', 'failed', 'expired')
        ORDER BY finished_at DESC, created_at DESC
        LIMIT 16
    `, workerID, modelID, sequence)

	if err != nil {
		return false, err
	}

	defer rows.Close()

	failures := 0
	var lastFinished int64

	for rows.Next() {
		var status string
		var finished int64

		if err := rows.Scan(
			&status, &finished,
		); err != nil {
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

	// Allow time for the next heartbeat to report
	// a successful runtime installation.
	if delay < provisioningInitialBackoff {
		delay = provisioningInitialBackoff
	}

	return time.Since(
		time.Unix(lastFinished, 0),
	) >= delay, nil
}

func scheduleModelProvision(
	ctx context.Context,
	workerID string,
) (*protocol.Job, error) {
	if masterModelCatalog == nil {
		return nil, nil
	}

	tx, err := db.BeginTx(ctx, nil)

	if err != nil {
		return nil, err
	}

	defer tx.Rollback()

	node, err := loadJobNode(
		ctx, tx, workerID,
	)

	if err == sql.ErrNoRows {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	if !modelNodeReady(node) {
		return nil, nil
	}

	sequence := masterModelCatalog.Sequence

	var selected *protocol.ModelDistribution

	for _, modelID := range automaticModelIDs() {
		if !automaticModelAllowed(workerID, modelID) {
			continue
		}

		if nodeHasVerifiedModel(node, modelID) {
			continue
		}

		candidate := masterModelDistribution(modelID)

		if candidate == nil {
			continue
		}

		if !modelJobCompatible(node, candidate.ID, sequence) {
			continue
		}

		allowed, err := modelProvisioningRetryAllowed(
			ctx, tx, workerID, candidate.ID, sequence,
		)

		if err != nil {
			return nil, err
		}

		if !allowed {
			continue
		}

		selected = candidate
		break
	}

	if selected == nil {
		return nil, nil
	}

	var globalActive int

	err = tx.QueryRowContext(ctx, `
        SELECT COUNT(*)
        FROM jobs

        WHERE type IN (
            'runtime_provision',
            'model_provision'
        )

        AND status IN ('queued', 'dispatched', 'running')
    `).Scan(&globalActive)

	if err != nil {
		return nil, err
	}

	if globalActive >= provisioningMaxConcurrent {
		return nil, nil
	}

	var workerActive int

	err = tx.QueryRowContext(ctx, `
        SELECT COUNT(*)
        FROM jobs
        WHERE status IN ('queued', 'dispatched', 'running')
        AND (
            worker_id = ?
            OR target_node_id = ?
        )
    `, workerID, workerID).Scan(&workerActive)

	if err != nil {
		return nil, err
	}

	if workerActive != 0 {
		return nil, nil
	}

	id, err := generateSecret()

	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()

	job := protocol.Job{
		ID:     id,
		Type:   protocol.JobModelProvision,
		Status: protocol.JobQueued,

		WorkerID:     workerID,
		TargetNodeID: workerID,

		ModelID:         selected.ID,
		CatalogSequence: sequence,

		CreatedAt: now,
		ExpiresAt: now.Add(modelJobTimeout),
	}

	_, err = tx.ExecContext(ctx, `
        INSERT INTO jobs (
            id, type, status, worker_id,
            target_node_id, created_at, expires_at,
            model_id, catalog_sequence
        ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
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
	)

	if err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	log.Printf(
		"Automatic model provisioning queued: worker=%s | model=%s | job=%s",
		node.Hostname,
		job.ModelID,
		job.ID,
	)

	return &job, nil
}
