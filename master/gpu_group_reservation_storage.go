package main

import (
	"ai-cluster/protocol"
	"context"
	"database/sql"
	"fmt"
)

func initGPUGroupReservationStorage(
	tx *sql.Tx,
) error {

	statements := []string{

		`CREATE TABLE IF NOT EXISTS job_gpu_reservations (
            job_id TEXT NOT NULL,
            resource_id TEXT NOT NULL,

            PRIMARY KEY (job_id, resource_id),

            FOREIGN KEY (job_id)
                REFERENCES jobs(id)
                ON DELETE CASCADE
        )`,

		`CREATE INDEX IF NOT EXISTS
            idx_job_gpu_reservations_resource
        ON job_gpu_reservations(resource_id)`,
	}

	for _, statement := range statements {

		if _, err := tx.Exec(statement); err != nil {
			return err
		}
	}

	if err := initGPUGroupReservationConstraints(tx); err != nil {
		return err
	}

	return initShardingExclusivityConstraints(tx)
}

// The caller must roll back the entire job creation
// transaction if any group reservation fails.
func reserveAdditionalGPUResources(
	ctx context.Context,
	tx *sql.Tx,
	jobID string,
	primary string,
	resources []string,
) error {

	canonical, err :=
		protocol.CanonicalGPUResourceGroup(resources)

	if err != nil {
		return err
	}

	if len(canonical) < 2 ||
		!protocol.ValidGPUResourceID(primary) {

		return fmt.Errorf("invalid GPU group reservation")
	}

	found := false

	for _, resource := range canonical {

		if resource == primary {
			found = true
			break
		}
	}

	if !found {
		return fmt.Errorf("primary GPU missing from group")
	}

	var storedPrimary string

	err = tx.QueryRowContext(ctx, `
        SELECT gpu_resource_id
        FROM jobs
        WHERE id = ?
        AND type = 'inference'
        AND status = 'queued'
        AND worker_id = target_node_id
    `, jobID).Scan(&storedPrimary)

	if err != nil {
		return err
	}

	if storedPrimary != primary {
		return fmt.Errorf("GPU group primary mismatch")
	}

	for _, resource := range canonical {

		if resource == primary {
			continue
		}

		if _, err := tx.ExecContext(ctx, `
            INSERT INTO job_gpu_reservations (
                job_id, resource_id
            ) VALUES (?, ?)
        `, jobID, resource); err != nil {

			return fmt.Errorf(
				"reserve GPU group member: %w", err,
			)
		}
	}

	return nil
}

func loadReservedGPUResources(
	ctx context.Context,
	tx *sql.Tx,
	jobID string,
	primary string,
) ([]string, error) {

	rows, err := tx.QueryContext(ctx, `
        SELECT resource_id
        FROM job_gpu_reservations
        WHERE job_id = ?
        ORDER BY resource_id
    `, jobID)

	if err != nil {
		return nil, err
	}

	defer rows.Close()

	var resources []string

	if primary != "" {
		resources = append(resources, primary)
	}

	for rows.Next() {

		var resource string

		if err := rows.Scan(&resource); err != nil {
			return nil, err
		}

		if primary == "" {
			return nil, fmt.Errorf(
				"GPU group missing primary reservation",
			)
		}

		resources = append(resources, resource)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	if len(resources) == 0 {
		return nil, nil
	}

	return protocol.CanonicalGPUResourceGroup(resources)
}
