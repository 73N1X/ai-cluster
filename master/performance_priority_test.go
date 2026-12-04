package main

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestPerformanceForegroundPriority(t *testing.T) {

	setupJobTest(t)

	ctx := context.Background()

	workerID := strings.Repeat("a", 32)
	credential := strings.Repeat("b", 64)

	insertJobTestNode(
		t, workerID, credential, "100.64.0.10",
	)

	foregroundWorkerID := strings.Repeat("e", 32)

	insertJobTestNode(
		t,
		foregroundWorkerID,
		strings.Repeat("f", 64),
		"100.64.0.11",
	)

	insert := func(
		id string,
		assignedWorkerID string,
		status string,
		request string,
	) {

		t.Helper()

		now := time.Now().Unix()

		_, err := db.Exec(`
            INSERT INTO jobs (
                id, type, status,
                worker_id, target_node_id,
                created_at, expires_at,
                inference_request
            ) VALUES (?, 'inference', ?, ?, ?, ?, ?, ?)
        `,
			id,
			status,
			assignedWorkerID,
			assignedWorkerID,
			now,
			now+720,
			request,
		)

		if err != nil {
			t.Fatal(err)
		}
	}

	pending := func(expected bool) {

		t.Helper()

		tx, err := db.BeginTx(ctx, nil)

		if err != nil {
			t.Fatal(err)
		}

		defer tx.Rollback()

		actual, err := foregroundInferencePending(ctx, tx)

		if err != nil || actual != expected {
			t.Fatalf(
				"pending=%v expected=%v err=%v",
				actual, expected, err,
			)
		}
	}

	benchmarkID := strings.Repeat("c", 64)
	foregroundID := strings.Repeat("d", 64)

	pending(false)

	insert(
		benchmarkID,
		workerID,
		"queued",
		`{"benchmark_profile":"basic-v1"}`,
	)

	pending(false)

	insert(
		foregroundID,
		foregroundWorkerID,
		"queued",
		`{"prompt":"foreground request"}`,
	)

	pending(true)

	if _, err := db.Exec(`
        UPDATE jobs
        SET status = 'running'
        WHERE id = ?
    `, foregroundID); err != nil {
		t.Fatal(err)
	}

	pending(true)

	if _, err := db.Exec(`
        UPDATE jobs
        SET status = 'completed'
        WHERE id = ?
    `, foregroundID); err != nil {
		t.Fatal(err)
	}

	pending(false)
}

func TestPerformancePreemptionSafety(t *testing.T) {

	setupJobTest(t)

	ctx := context.Background()

	workerID := strings.Repeat("a", 32)

	insertJobTestNode(
		t,
		workerID,
		strings.Repeat("b", 64),
		"100.64.0.10",
	)

	cases := []struct {
		ID             string
		Status         string
		Request        string
		Preempt        bool
		ExpectedStatus string
	}{
		{
			strings.Repeat("c", 64),
			"queued",
			`{"benchmark_profile":"basic-v1"}`,
			true,
			"failed",
		},
		{
			strings.Repeat("d", 64),
			"dispatched",
			`{"benchmark_profile":"context-8k-v1"}`,
			true,
			"dispatched",
		},
		{
			strings.Repeat("e", 64),
			"running",
			`{"benchmark_profile":"context-32k-v1"}`,
			true,
			"running",
		},
		{
			strings.Repeat("f", 64),
			"running",
			`{"prompt":"user request"}`,
			false,
			"running",
		},
	}

	for _, tc := range cases {

		now := time.Now().Unix()

		_, err := db.Exec(`
            INSERT INTO jobs (
                id, type, status,
                worker_id, target_node_id,
                created_at, expires_at,
                inference_request
            ) VALUES (?, 'inference', ?, ?, ?, ?, ?, ?)
        `,
			tc.ID,
			tc.Status,
			workerID,
			workerID,
			now,
			now+720,
			tc.Request,
		)

		if err != nil {
			t.Fatal(err)
		}

		tx, err := db.BeginTx(ctx, nil)

		if err != nil {
			t.Fatal(err)
		}

		changed, err := requestPerformancePreemption(
			ctx, tx, workerID, tc.ID,
		)

		if err != nil || changed != tc.Preempt {

			tx.Rollback()

			t.Fatalf(
				"preemption=%v expected=%v err=%v",
				changed, tc.Preempt, err,
			)
		}

		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}

		var status string
		var cancelled bool

		err = db.QueryRow(`
            SELECT status, cancel_requested
            FROM jobs
            WHERE id = ?
        `, tc.ID).Scan(&status, &cancelled)

		if err != nil {
			t.Fatal(err)
		}

		if status != tc.ExpectedStatus ||
			cancelled != tc.Preempt {

			t.Fatalf(
				"status=%s cancelled=%v",
				status, cancelled,
			)
		}

		// Test case complete. Simulate terminal acknowledgement
		// before inserting the next worker-wide reservation.
		if _, err := db.Exec(`
			UPDATE jobs
			SET status = 'failed', finished_at = ?
			WHERE id = ?
			AND status IN ('queued', 'dispatched', 'running')
		`, time.Now().Unix(), tc.ID); err != nil {
			t.Fatal(err)
		}
	}

	t.Log("Queued benchmark preemption verified")
	t.Log("Dispatched state preserved")
	t.Log("Running state preserved")
	t.Log("Foreground inference protected")
}
