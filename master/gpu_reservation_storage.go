package main

import (
	"ai-cluster/protocol"
	"context"
	"database/sql"
	"fmt"
)

func initGPUReservationStorage() error {

	tx, err := db.Begin()

	if err != nil {
		return err
	}

	defer tx.Rollback()

	rows, err := tx.Query(
		"PRAGMA table_info(jobs)",
	)

	if err != nil {
		return err
	}

	exists := false

	for rows.Next() {

		var cid, notNull, primaryKey int
		var name, columnType string
		var defaultValue any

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

		if name == "gpu_resource_id" {
			exists = true
		}
	}

	err = rows.Err()
	rows.Close()

	if err != nil {
		return err
	}

	if !exists {

		_, err := tx.Exec(`
            ALTER TABLE jobs
            ADD COLUMN gpu_resource_id
            TEXT NOT NULL DEFAULT ''
        `)

		if err != nil {
			return fmt.Errorf(
				"GPU resource migration: %w", err,
			)
		}
	}

	_, err = tx.Exec(`
        CREATE UNIQUE INDEX IF NOT EXISTS
            idx_jobs_active_gpu_resource

        ON jobs(worker_id, gpu_resource_id)

        WHERE gpu_resource_id != ''
        AND status IN (
            'queued',
            'dispatched',
            'running'
        )
    `)

	if err != nil {
		return err
	}

	if err := initGPUReservationConstraints(tx); err != nil {
		return err
	}

	if _, err := tx.Exec(`
        CREATE UNIQUE INDEX IF NOT EXISTS
            idx_jobs_active_global_worker

        ON jobs(worker_id)

        WHERE gpu_resource_id = ''
        AND status IN (
            'queued',
            'dispatched',
            'running'
        )
    `); err != nil {
		return err
	}

	if _, err := tx.Exec(`
        DROP INDEX IF EXISTS idx_jobs_active_worker
    `); err != nil {
		return err
	}

	if err := initGPUGroupReservationStorage(tx); err != nil {
		return err
	}

	return tx.Commit()
}

func loadJobGPUReservation(
	ctx context.Context,
	tx *sql.Tx,
	job *protocol.Job,
) error {

	err := tx.QueryRowContext(ctx, `
        SELECT gpu_resource_id
        FROM jobs
        WHERE id = ?
    `, job.ID).Scan(&job.GPUResourceID)

	if err != nil {
		return err
	}

	if job.GPUResourceID != "" &&
		!protocol.ValidGPUResourceID(job.GPUResourceID) {

		return fmt.Errorf("invalid stored GPU reservation")
	}

	return nil
}
