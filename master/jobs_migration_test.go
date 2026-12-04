package main

import (
	"strings"
	"testing"
	"time"
)

func TestRuntimeJobStorageMigration(t *testing.T) {
	setupJobTest(t)

	workerID := strings.Repeat("a", 32)

	insertJobTestNode(
		t,
		workerID,
		strings.Repeat("c", 64),
		"100.64.0.1",
	)

	if _, err := db.Exec(
		"ALTER TABLE jobs DROP COLUMN runtime_id",
	); err != nil {
		t.Fatal(err)
	}

	if _, err := db.Exec(
		"ALTER TABLE jobs DROP COLUMN catalog_sequence",
	); err != nil {
		t.Fatal(err)
	}

	id := strings.Repeat("e", 64)

	now := time.Now().Unix()

	_, err := db.Exec(`
        INSERT INTO jobs (
            id, type, status, worker_id,
            target_node_id, created_at, expires_at
        ) VALUES (?, ?, ?, ?, ?, ?, ?)
    `,
		id,
		"benchmark_tcp",
		"completed",
		workerID,
		workerID,
		now-100,
		now+200,
	)

	if err != nil {
		t.Fatal(err)
	}

	if err := initJobStorage(); err != nil {
		t.Fatal(err)
	}

	// Second initialization must also succeed.
	if err := initJobStorage(); err != nil {
		t.Fatal(err)
	}

	var runtimeID string
	var sequence uint64
	var status string

	err = db.QueryRow(`
        SELECT runtime_id, catalog_sequence, status
        FROM jobs WHERE id = ?
    `, id).Scan(
		&runtimeID,
		&sequence,
		&status,
	)

	if err != nil {
		t.Fatal(err)
	}

	if runtimeID != "" ||
		sequence != 0 ||
		status != "completed" {
		t.Fatal("Existing job changed during migration")
	}

	t.Log("Existing SQLite job preserved")
	t.Log("Runtime columns migrated")
	t.Log("Repeated migration successful")
}
