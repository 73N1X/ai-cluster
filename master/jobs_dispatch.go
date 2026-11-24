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

	if !benchmarkNodeReady(&node, true) {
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

	now := time.Now().Unix()

	job, err := scanJob(tx.QueryRowContext(ctx, `
        SELECT j.id, j.type, j.status, j.worker_id,
               j.target_node_id, j.created_at, j.expires_at
        FROM jobs j
        JOIN nodes n ON n.id = j.worker_id
        WHERE j.worker_id = ?
        AND n.credential_hash = ?
        AND n.revoked = 0
        AND j.status IN ('queued', 'dispatched')
        AND j.expires_at > ?
        ORDER BY j.created_at ASC
        LIMIT 1
    `, node.ID, credentialHash, now))

	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	// Allow sufficient time for both transfer directions.
	if time.Until(job.ExpiresAt) < 140*time.Second {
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

	_, err = tx.ExecContext(ctx, `
        UPDATE jobs
        SET status = 'dispatched'
        WHERE id = ?
        AND status IN ('queued', 'dispatched')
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
