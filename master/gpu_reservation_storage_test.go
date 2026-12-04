package main

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestGPUReservationStorageIntegration(t *testing.T) {

	setupJobTest(t)

	worker := strings.Repeat("a", 32)
	peer := strings.Repeat("b", 32)

	insertJobTestNode(
		t, worker,
		strings.Repeat("1", 64),
		"100.64.0.10",
	)

	insertJobTestNode(
		t, peer,
		strings.Repeat("2", 64),
		"100.64.0.11",
	)

	now := time.Now().Unix()

	insert := func(
		id, jobType, source, target, resource string,
	) error {

		_, err := db.Exec(`
            INSERT INTO jobs (
                id, type, status,
                worker_id, target_node_id,
                created_at, expires_at,
                gpu_resource_id
            ) VALUES (
                ?, ?, 'queued',
                ?, ?, ?, ?, ?
            )
        `,
			id,
			jobType,
			source,
			target,
			now,
			now+600,
			resource,
		)

		return err
	}

	finish := func(id string) {

		t.Helper()

		if _, err := db.Exec(`
            UPDATE jobs
            SET status = 'completed',
                finished_at = ?
            WHERE id = ?
        `, now, id); err != nil {

			t.Fatal(err)
		}
	}

	available := func(resource string) bool {

		t.Helper()

		ctx := context.Background()

		tx, err := db.BeginTx(ctx, nil)

		if err != nil {
			t.Fatal(err)
		}

		defer tx.Rollback()

		result, err := gpuReservationAvailable(
			ctx, tx, worker, resource,
		)

		if err != nil {
			t.Fatal(err)
		}

		return result
	}

	first := "pci/0000:01:00.0"
	second := "pci/0000:02:00.0"

	if err := insert(
		"job-a", "inference",
		worker, worker, first,
	); err != nil {

		t.Fatal(err)
	}

	if available(first) {
		t.Fatal("Reserved GPU reported available")
	}

	if !available(second) {
		t.Fatal("Independent GPU reported unavailable")
	}

	if available("") {
		t.Fatal("Global reservation incorrectly available")
	}

	if err := insert(
		"job-b", "inference",
		worker, worker, second,
	); err != nil {

		t.Fatal("Independent GPU rejected", err)
	}

	if err := insert(
		"job-conflict", "inference",
		worker, worker, first,
	); err == nil {

		t.Fatal("Duplicate GPU reservation accepted")
	}

	if err := insert(
		"job-global", "inference",
		worker, worker, "",
	); err == nil {

		t.Fatal("Global job accepted during GPU reservations")
	}

	if err := insert(
		"job-network", "benchmark",
		peer, worker, "",
	); err == nil {

		t.Fatal("Network benchmark targeted occupied Worker")
	}

	if _, err := db.Exec(`
        UPDATE jobs
        SET gpu_resource_id = ?
        WHERE id = 'job-b'
    `, first); err == nil {

		t.Fatal("Conflicting reservation update accepted")
	}

	finish("job-a")

	if !available(first) {
		t.Fatal("Completed GPU reservation not released")
	}

	if err := insert(
		"job-c", "inference",
		worker, worker, first,
	); err != nil {

		t.Fatal("Released GPU could not be reassigned", err)
	}

	finish("job-b")
	finish("job-c")

	if err := insert(
		"job-exclusive", "inference",
		worker, worker, "",
	); err != nil {

		t.Fatal("Global reservation rejected", err)
	}

	if available(first) || available(second) {
		t.Fatal("Global reservation failed to block GPUs")
	}

	if err := insert(
		"job-after-global", "inference",
		worker, worker, first,
	); err == nil {

		t.Fatal("GPU reservation accepted during global job")
	}

	finish("job-exclusive")

	if err := insert(
		"job-invalid", "benchmark",
		worker, peer, first,
	); err == nil {

		t.Fatal("Network benchmark received GPU reservation")
	}

	if err := insert(
		"job-final", "inference",
		worker, worker, first,
	); err != nil {

		t.Fatal(err)
	}

	// Confirm that the migration is idempotent.
	if err := initGPUReservationStorage(); err != nil {
		t.Fatal("Repeated reservation migration failed", err)
	}

	if available(first) {
		t.Fatal("Reservation lost during repeated migration")
	}
}
