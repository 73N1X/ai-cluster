package main

import (
	"strings"
	"testing"
	"time"
)

func TestModelJobStorageMigration(t *testing.T) {
	setupJobTest(t)

	workerID := strings.Repeat("a", 32)

	insertJobTestNode(
		t,
		workerID,
		strings.Repeat("b", 64),
		"100.64.0.1",
	)

	_, err := db.Exec(
		"ALTER TABLE jobs DROP COLUMN model_id",
	)

	if err != nil {
		t.Fatal(err)
	}

	jobID := strings.Repeat("c", 64)
	now := time.Now().Unix()

	_, err = db.Exec(`
        INSERT INTO jobs (
            id, type, status,
            worker_id, target_node_id,
            created_at, expires_at,
            runtime_id, catalog_sequence
        ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
    `,
		jobID,
		"runtime_provision",
		"completed",
		workerID,
		workerID,
		now-120,
		now+3600,
		"llama-b12674-cuda13.5-win-amd64",
		1,
	)

	if err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 2; i++ {
		if err := initJobStorage(); err != nil {
			t.Fatal(err)
		}
	}

	var modelID, runtimeID, status string
	var sequence uint64

	err = db.QueryRow(`
        SELECT model_id, runtime_id,
               catalog_sequence, status
        FROM jobs
        WHERE id = ?
    `, jobID).Scan(
		&modelID,
		&runtimeID,
		&sequence,
		&status,
	)

	if err != nil {
		t.Fatal(err)
	}

	if modelID != "" ||
		runtimeID != "llama-b12674-cuda13.5-win-amd64" ||
		sequence != 1 ||
		status != "completed" {
		t.Fatal("Existing runtime job modified")
	}

	t.Log("Model column migrated successfully")
	t.Log("Previous runtime job preserved")
	t.Log("Repeated migration verified")
}
