package main

import (
	"ai-cluster/protocol"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"time"
)

const (
	provisioningInterval       = 15 * time.Second
	provisioningMaxConcurrent  = 4
	provisioningInitialBackoff = time.Minute
	provisioningMaxBackoff     = time.Hour
)

func provisioningBackoff(failures int) time.Duration {
	if failures <= 0 {
		return 0
	}

	delay := provisioningInitialBackoff

	for i := 1; i < failures; i++ {
		delay *= 2

		if delay >= provisioningMaxBackoff {
			return provisioningMaxBackoff
		}
	}

	return delay
}

func automaticProvisioningEnabled() bool {
	return os.Getenv("CLUSTER_AUTO_PROVISION") == "1"
}

func provisioningCandidates(
	ctx context.Context,
) ([]protocol.Node, error) {
	rows, err := db.QueryContext(ctx, `
        SELECT payload, last_seen
        FROM nodes
        WHERE revoked = 0
        AND last_seen >= ?
        ORDER BY last_seen DESC, id ASC
    `, time.Now().Add(-NodeTimeout).Unix())

	if err != nil {
		return nil, err
	}

	defer rows.Close()

	result := make([]protocol.Node, 0)

	for rows.Next() {
		var payload string
		var lastSeen int64

		if err := rows.Scan(
			&payload,
			&lastSeen,
		); err != nil {
			return nil, err
		}

		var node protocol.Node

		if err := json.Unmarshal(
			[]byte(payload), &node,
		); err != nil {
			continue
		}

		node.LastSeen = time.Unix(
			lastSeen, 0,
		).UTC()

		result = append(result, node)
	}

	return result, rows.Err()
}

func runtimeProvisioningRetryAllowed(
	ctx context.Context,
	tx *sql.Tx,
	workerID string,
	runtimeID string,
	sequence uint64,
) (bool, error) {
	rows, err := tx.QueryContext(ctx, `
        SELECT status, COALESCE(finished_at, expires_at)
        FROM jobs
        WHERE worker_id = ?
        AND type = 'runtime_provision'
        AND runtime_id = ?
        AND catalog_sequence = ?
        AND status IN ('completed', 'failed', 'expired')
        ORDER BY finished_at DESC, created_at DESC
        LIMIT 16
    `, workerID, runtimeID, sequence)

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

func scheduleRuntimeProvision(
	ctx context.Context,
	workerID string,
) (*protocol.Job, error) {
	if masterRuntimeCatalog == nil {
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

	if !runtimeNodeEligible(node) {
		return nil, nil
	}

	// Normalize persisted telemetry before trusting
	// readiness from an earlier heartbeat.
	normalizeRuntimeTelemetry(node)

	if node.Compute != nil &&
		node.Compute.RuntimeReady {
		return nil, nil
	}

	selected, err := selectNodeRuntime(node)

	if err != nil {
		return nil, nil
	}

	sequence := masterRuntimeCatalog.Sequence

	if !runtimeJobCompatible(
		node,
		selected.ID,
		sequence,
	) {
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

	allowed, err := runtimeProvisioningRetryAllowed(
		ctx,
		tx,
		workerID,
		selected.ID,
		sequence,
	)

	if err != nil || !allowed {
		return nil, err
	}

	id, err := generateSecret()

	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()

	job := protocol.Job{
		ID:     id,
		Type:   protocol.JobRuntimeProvision,
		Status: protocol.JobQueued,

		WorkerID:     workerID,
		TargetNodeID: workerID,

		RuntimeID:       selected.ID,
		CatalogSequence: sequence,

		CreatedAt: now,
		ExpiresAt: now.Add(runtimeJobTimeout),
	}

	_, err = tx.ExecContext(ctx, `
        INSERT INTO jobs (
            id, type, status, worker_id,
            target_node_id, created_at, expires_at,
            runtime_id, catalog_sequence
        ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
    `,
		job.ID,
		job.Type,
		job.Status,
		job.WorkerID,
		job.TargetNodeID,
		job.CreatedAt.Unix(),
		job.ExpiresAt.Unix(),
		job.RuntimeID,
		job.CatalogSequence,
	)

	if err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	log.Printf(
		"Automatic runtime provisioning queued: worker=%s | runtime=%s | job=%s",
		node.Hostname,
		job.RuntimeID,
		job.ID,
	)

	return &job, nil
}

func runProvisioningPass(
	ctx context.Context,
) error {
	if masterRuntimeCatalog == nil {
		return nil
	}

	if err := expireJobs(ctx); err != nil {
		return err
	}

	candidates, err := provisioningCandidates(ctx)

	if err != nil {
		return err
	}

	for _, node := range candidates {
		if err := ctx.Err(); err != nil {
			return err
		}

		if _, err := scheduleRuntimeProvision(
			ctx, node.ID,
		); err != nil {
			log.Printf(
				"Automatic provisioning failed: worker=%s | error=%v",
				node.ID,
				err,
			)
		}
		if _, err := scheduleModelProvision(
			ctx, node.ID,
		); err != nil {
			log.Printf(
				"Automatic model provisioning failed: worker=%s | error=%v",
				node.ID,
				err,
			)
		}

		if _, err := schedulePerformanceBenchmark(
			ctx, node.ID,
		); err != nil {
			log.Printf(
				"Automatic performance benchmark failed: worker=%s | error=%v",
				node.ID,
				err,
			)
		}

	}

	return nil
}

func runProvisioningScheduler(
	ctx context.Context,
) {
	if !automaticProvisioningEnabled() {
		log.Print(
			"Automatic provisioning: DISABLED",
		)
		return
	}

	if masterRuntimeCatalog == nil {
		log.Print(
			"Automatic provisioning: catalog unavailable",
		)
		return
	}

	log.Print(
		"Automatic provisioning scheduler: ENABLED",
	)

	log.Printf(
		"Provisioning interval=%s | max_concurrent=%d",
		provisioningInterval,
		provisioningMaxConcurrent,
	)

	ticker := time.NewTicker(
		provisioningInterval,
	)

	defer ticker.Stop()

	for {
		passCtx, cancel := context.WithTimeout(
			ctx, 10*time.Second,
		)

		err := runProvisioningPass(passCtx)

		cancel()

		if err != nil && ctx.Err() == nil {
			log.Print(fmt.Errorf(
				"provisioning scheduler: %w",
				err,
			))
		}

		select {
		case <-ctx.Done():
			return

		case <-ticker.C:
		}
	}
}
