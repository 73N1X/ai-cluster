package main

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"
)

func TestGPUGroupReservationIntegration(t *testing.T) {

	setupJobTest(t)

	ctx := context.Background()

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

	a := "pci/0000:01:00.0"
	b := "pci/0000:02:00.0"
	c := "pci/0000:03:00.0"
	d := "pci/0000:04:00.0"

	now := time.Now().Unix()

	insert := func(
		tx *sql.Tx,
		id, source, target, resource, jobType string,
	) error {

		_, err := tx.ExecContext(ctx, `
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

	single := func(
		id, source, target, resource, jobType string,
	) error {

		tx, err := db.BeginTx(ctx, nil)

		if err != nil {
			return err
		}

		defer tx.Rollback()

		if err := insert(
			tx, id, source, target, resource, jobType,
		); err != nil {
			return err
		}

		return tx.Commit()
	}

	group := func(
		id, primary string,
		resources []string,
	) error {

		tx, err := db.BeginTx(ctx, nil)

		if err != nil {
			return err
		}

		defer tx.Rollback()

		if err := insert(
			tx,
			id,
			worker,
			worker,
			primary,
			"inference",
		); err != nil {
			return err
		}

		if err := reserveAdditionalGPUResources(
			ctx,
			tx,
			id,
			primary,
			resources,
		); err != nil {
			return err
		}

		return tx.Commit()
	}

	available := func(resource string) bool {

		t.Helper()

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

	finish := func(id string) {

		t.Helper()

		_, err := db.Exec(`
            UPDATE jobs
            SET status = 'completed',
                finished_at = ?
            WHERE id = ?
        `, now, id)

		if err != nil {
			t.Fatal(err)
		}
	}

	t.Log("Reserve GPU A+B atomically")

	if err := group(
		"group-ab", a, []string{a, b},
	); err != nil {
		t.Fatal(err)
	}

	if available(a) || available(b) {
		t.Fatal("Group reservation not enforced")
	}

	if !available(c) || !available(d) {
		t.Fatal("Unrelated GPU blocked")
	}

	t.Log("Reject direct allocation of secondary member")

	if err := single(
		"conflict-b", worker, worker, b, "inference",
	); err == nil {
		t.Fatal("Secondary group member allocated twice")
	}

	t.Log("Allow independent inference on GPU C")

	if err := single(
		"single-c", worker, worker, c, "inference",
	); err != nil {
		t.Fatal(err)
	}

	t.Log("Reject Worker-wide execution")

	if err := single(
		"global", worker, worker, "", "inference",
	); err == nil {
		t.Fatal("Global job accepted")
	}

	if err := single(
		"network", peer, worker, "", "benchmark",
	); err == nil {
		t.Fatal("Network benchmark accepted")
	}

	t.Log("Reject group D+B and roll back GPU D")

	if err := group(
		"conflict-db", d, []string{d, b},
	); err == nil {
		t.Fatal("Overlapping group accepted")
	}

	if !available(d) {
		t.Fatal("Failed transaction leaked GPU D reservation")
	}

	var leaked int

	if err := db.QueryRow(`
        SELECT COUNT(*) FROM jobs
        WHERE id = 'conflict-db'
    `).Scan(&leaked); err != nil {
		t.Fatal(err)
	}

	if leaked != 0 {
		t.Fatal("Failed group job remained in storage")
	}

	t.Log("Reject active membership mutation")

	if _, err := db.Exec(`
        DELETE FROM job_gpu_reservations
        WHERE job_id = 'group-ab'
    `); err == nil {
		t.Fatal("Active group member removed")
	}

	if _, err := db.Exec(`
        UPDATE job_gpu_reservations
        SET resource_id = ?
        WHERE job_id = 'group-ab'
    `, d); err == nil {
		t.Fatal("Active group identity modified")
	}

	t.Log("Dispatch and run group")

	for _, status := range []string{
		"dispatched", "running",
	} {

		if _, err := db.Exec(`
            UPDATE jobs
            SET status = ?
            WHERE id = 'group-ab'
        `, status); err != nil {
			t.Fatal(err)
		}
	}

	t.Log("Verify stored group membership")

	func() {

		tx, err := db.BeginTx(ctx, nil)

		if err != nil {
			t.Fatal(err)
		}

		defer tx.Rollback()

		resources, err := loadReservedGPUResources(
			ctx, tx, "group-ab", a,
		)

		if err != nil {
			t.Fatal(err)
		}

		if len(resources) != 2 ||
			resources[0] != a ||
			resources[1] != b {

			t.Fatal("Stored group identity mismatch")
		}
	}()

	t.Log("Verify idempotent migration")

	if err := initGPUReservationStorage(); err != nil {
		t.Fatal(err)
	}

	if available(a) || available(b) {
		t.Fatal("Migration lost active reservations")
	}

	t.Log("Release all group members")

	finish("group-ab")

	if !available(a) || !available(b) {
		t.Fatal("Completed group did not release resources")
	}

	if available(c) {
		t.Fatal("Independent job incorrectly released")
	}

	t.Log("Reserve released GPU B")

	if err := single(
		"single-b", worker, worker, b, "inference",
	); err != nil {
		t.Fatal(err)
	}

	t.Log("Reject reactivation of completed group")

	if _, err := db.Exec(`
        UPDATE jobs
        SET status = 'queued'
        WHERE id = 'group-ab'
    `); err == nil {
		t.Fatal("Completed group reactivated")
	}

	finish("single-b")
	finish("single-c")

	t.Log("Verify all resources released")

	for _, resource := range []string{a, b, c, d, ""} {

		if !available(resource) {
			t.Fatal("Reservation leaked:", resource)
		}
	}

	t.Log("GPU group reservation lifecycle complete")
}
