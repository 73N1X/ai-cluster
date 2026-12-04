package main

import (
	"ai-cluster/protocol"
	"context"
	"strings"
	"testing"
	"time"
)

func TestPerformancePreemptionCooldown(t *testing.T) {

	setupJobTest(t)

	ctx := context.Background()

	workerID := strings.Repeat("a", 32)
	jobID := strings.Repeat("c", 64)

	insertJobTestNode(
		t,
		workerID,
		strings.Repeat("b", 64),
		"100.64.0.10",
	)

	now := time.Now()

	const requestJSON = `{"benchmark_profile":"basic-v1"}`

	job := &protocol.Job{
		ID:              jobID,
		WorkerID:        workerID,
		ModelID:         "generic-model",
		CatalogSequence: 1,
	}

	_, err := db.Exec(`
        INSERT INTO jobs (
            id,
            type,
            status,
            worker_id,
            target_node_id,
            model_id,
            catalog_sequence,
            inference_request,
            created_at,
            expires_at,
            finished_at,
            cancel_requested
        ) VALUES (
            ?, 'inference', 'failed',
            ?, ?, ?, ?, ?, ?, ?, ?, 1
        )
    `,
		jobID,
		workerID,
		workerID,
		job.ModelID,
		job.CatalogSequence,
		requestJSON,
		now.Add(-time.Minute).Unix(),
		now.Add(11*time.Minute).Unix(),
		now.Unix(),
	)

	if err != nil {
		t.Fatal(err)
	}

	check := func(expected bool) {

		t.Helper()

		tx, err := db.BeginTx(ctx, nil)

		if err != nil {
			t.Fatal(err)
		}

		defer tx.Rollback()

		allowed, err := performanceRetryAllowed(
			ctx, tx, job, requestJSON,
		)

		if err != nil || allowed != expected {

			t.Fatalf(
				"allowed=%v expected=%v err=%v",
				allowed, expected, err,
			)
		}
	}

	check(false)

	if _, err := db.Exec(`
        UPDATE jobs
        SET finished_at = ?
        WHERE id = ?
    `,
		now.Add(-3*time.Minute).Unix(),
		jobID,
	); err != nil {

		t.Fatal(err)
	}

	check(true)

	t.Log("Recent preemption cooldown verified")
	t.Log("Cancelled benchmark excluded from failure backoff")
}

func TestPerformanceObservationRetention(t *testing.T) {

	setupJobTest(t)

	ctx := context.Background()

	workerID := strings.Repeat("a", 32)

	insertJobTestNode(
		t,
		workerID,
		strings.Repeat("b", 64),
		"100.64.0.10",
	)

	now := time.Now()

	oldID := strings.Repeat("c", 64)
	recentID := strings.Repeat("d", 64)

	insert := func(id string, measured time.Time) {

		t.Helper()

		_, err := db.Exec(`
            INSERT INTO jobs (
                id, type, status,
                worker_id, target_node_id,
                created_at, expires_at,
                model_id, catalog_sequence
            ) VALUES (
                ?, 'inference', 'completed',
                ?, ?, ?, ?, 'generic-model', 1
            )
        `,
			id,
			workerID,
			workerID,
			measured.Unix(),
			measured.Add(12*time.Minute).Unix(),
		)

		if err != nil {
			t.Fatal(err)
		}

		_, err = db.Exec(`
            INSERT INTO performance_observations (
                job_id,
                worker_id,
                gpu_uuid,
                backend,
                runtime_id,
                model_id,
                catalog_sequence,
                driver_api,
                driver_uuid,
                driver_version,
                context_tokens,
                prompt_tokens,
                generated_tokens,
                requested_max_tokens,
                prompt_tokens_per_second,
                tokens_per_second,
                startup_ms,
                generation_ms,
                duration_ms,
                engine_reused,
                streaming,
                vram_total_bytes,
                vram_free_before_bytes,
                vram_estimated_bytes,
                model_buffer_bytes,
                finish_reason,
                measured_at
            ) VALUES (
                ?, ?,
                'gpu-11111111-1111-1111-1111-111111111111',
                'CUDA',
                'generic-runtime',
                'generic-model',
                1, 13000, '', 0,
                8192, 2048, 256, 512,
                1000, 128,
                1000, 2000, 5500,
                0, 0,
                8589934592,
                7516192768,
                5368709120,
                3221225472,
                'stop',
                ?
            )
        `,
			id,
			workerID,
			measured.Unix(),
		)

		if err != nil {
			t.Fatal(err)
		}
	}

	insert(
		oldID,
		now.Add(-8*24*time.Hour),
	)

	insert(
		recentID,
		now.Add(-time.Hour),
	)

	tx, err := db.BeginTx(ctx, nil)

	if err != nil {
		t.Fatal(err)
	}

	defer tx.Rollback()

	deleted, err := prunePerformanceObservations(
		ctx, tx, now,
	)

	if err != nil || deleted != 1 {
		t.Fatalf("deleted=%d err=%v", deleted, err)
	}

	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	var remaining string

	if err := db.QueryRow(`
        SELECT job_id
        FROM performance_observations
    `).Scan(&remaining); err != nil {

		t.Fatal(err)
	}

	if remaining != recentID {
		t.Fatal("recent observation incorrectly removed")
	}

	var jobs int

	if err := db.QueryRow(`
        SELECT COUNT(*)
        FROM jobs
        WHERE id IN (?, ?)
    `, oldID, recentID).Scan(&jobs); err != nil {

		t.Fatal(err)
	}

	if jobs != 2 {
		t.Fatal("observation retention removed original jobs")
	}

	t.Log("Expired observations removed")
	t.Log("Recent observations preserved")
	t.Log("Original jobs preserved")
}
