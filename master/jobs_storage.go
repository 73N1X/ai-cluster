package main

import (
	"ai-cluster/protocol"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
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
            model_id TEXT NOT NULL DEFAULT '',
inference_request TEXT NOT NULL DEFAULT '',
runtime_id TEXT NOT NULL DEFAULT '',
            catalog_sequence INTEGER NOT NULL DEFAULT 0,

            FOREIGN KEY(worker_id) REFERENCES nodes(id),
            FOREIGN KEY(target_node_id) REFERENCES nodes(id)
        )`,

		`CREATE INDEX IF NOT EXISTS idx_jobs_worker
         ON jobs(worker_id, status, expires_at)`,
	}

	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			return err
		}
	}

	if err := migrateRuntimeJobColumns(); err != nil {
		return err
	}

	if err := initGPUReservationStorage(); err != nil {
		return err
	}

	if err := initDistributedInferenceStorage(); err != nil {
		return err
	}

	if err := initPerformanceStorage(); err != nil {
		return err
	}

	return initPerformanceObservationStorage()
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
		&job.RuntimeID,
		&job.CatalogSequence,
		&job.ModelID,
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

func migrateRuntimeJobColumns() error {
	rows, err := db.Query("PRAGMA table_info(jobs)")

	if err != nil {
		return err
	}

	columns := make(map[string]bool)

	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, columnType string
		var defaultValue sql.NullString

		if err := rows.Scan(
			&cid,
			&name,
			&columnType,
			&notNull,
			&defaultValue,
			&primaryKey,
		); err != nil {
			rows.Close()
			return err
		}

		columns[name] = true
	}

	err = rows.Err()
	rows.Close()

	if err != nil {
		return err
	}

	migrations := []struct {
		name      string
		statement string
	}{
		{
			"inference_request",
			"ALTER TABLE jobs ADD COLUMN inference_request TEXT NOT NULL DEFAULT ''",
		},
		{
			"model_id",
			"ALTER TABLE jobs ADD COLUMN model_id TEXT NOT NULL DEFAULT ''",
		},
		{
			"runtime_id",
			"ALTER TABLE jobs ADD COLUMN runtime_id TEXT NOT NULL DEFAULT ''",
		},
		{
			"catalog_sequence",
			"ALTER TABLE jobs ADD COLUMN catalog_sequence INTEGER NOT NULL DEFAULT 0",
		},
	}

	tx, err := db.Begin()

	if err != nil {
		return err
	}

	defer tx.Rollback()

	migrations = append(migrations, struct {
		name      string
		statement string
	}{
		"cancel_requested",
		"ALTER TABLE jobs ADD COLUMN cancel_requested INTEGER NOT NULL DEFAULT 0",
	})

	for _, migration := range migrations {
		if columns[migration.name] {
			continue
		}

		if _, err := tx.Exec(migration.statement); err != nil {
			return fmt.Errorf(
				"job migration %s: %w",
				migration.name,
				err,
			)
		}
	}

	return tx.Commit()
}
