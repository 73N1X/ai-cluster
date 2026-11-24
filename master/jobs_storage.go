package main

import (
	"ai-cluster/protocol"
	"context"
	"database/sql"
	"encoding/json"
	"time"
)

func initJobStorage() error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS jobs (
            id TEXT PRIMARY KEY,
            type TEXT NOT NULL,
            status TEXT NOT NULL,
            worker_id TEXT NOT NULL,
            target_node_id TEXT NOT NULL,
            created_at INTEGER NOT NULL,
            expires_at INTEGER NOT NULL,
            result TEXT,
            finished_at INTEGER,
            FOREIGN KEY(worker_id) REFERENCES nodes(id),
            FOREIGN KEY(target_node_id) REFERENCES nodes(id)
        )`,

		`CREATE INDEX IF NOT EXISTS idx_jobs_worker
         ON jobs(worker_id, status, expires_at)`,

		`CREATE UNIQUE INDEX IF NOT EXISTS idx_jobs_active_worker
         ON jobs(worker_id)
         WHERE status IN ('queued', 'dispatched', 'running')`,
	}

	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			return err
		}
	}

	return nil
}

func expireJobs(ctx context.Context) error {
	_, err := db.ExecContext(ctx, `
        UPDATE jobs
        SET status = 'expired',
            finished_at = ?
        WHERE expires_at <= ?
        AND status IN ('queued', 'dispatched', 'running')
    `, time.Now().Unix(), time.Now().Unix())

	return err
}

func scanJob(row interface {
	Scan(...any) error
}) (*protocol.Job, error) {

	var job protocol.Job
	var created, expires int64

	err := row.Scan(
		&job.ID,
		&job.Type,
		&job.Status,
		&job.WorkerID,
		&job.TargetNodeID,
		&created,
		&expires,
	)

	if err != nil {
		return nil, err
	}

	job.CreatedAt = time.Unix(created, 0).UTC()
	job.ExpiresAt = time.Unix(expires, 0).UTC()

	return &job, nil
}

func loadJobNode(
	ctx context.Context,
	tx *sql.Tx,
	id string,
) (*protocol.Node, error) {

	var payload string
	var lastSeen int64

	err := tx.QueryRowContext(ctx, `
        SELECT payload, last_seen FROM nodes
        WHERE id = ? AND revoked = 0
    `, id).Scan(&payload, &lastSeen)

	if err != nil {
		return nil, err
	}

	var node protocol.Node

	if err := json.Unmarshal(
		[]byte(payload), &node,
	); err != nil {
		return nil, err
	}

	node.LastSeen = time.Unix(lastSeen, 0).UTC()

	return &node, nil
}
