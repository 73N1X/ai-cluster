package main

import (
	"ai-cluster/protocol"
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestInferenceStorageMigration(t *testing.T) {
	setupJobTest(t)

	workerID := strings.Repeat("a", 32)
	credential := strings.Repeat("b", 64)

	insertJobTestNode(
		t,
		workerID,
		credential,
		"100.64.0.1",
	)

	// Reconstruct the schema before sharding constraints existed.
	// The production migration must restore these triggers.
	for _, trigger := range []string{
		"shard_exclusive_member_insert",
		"shard_exclusive_job_INSERT",
		"shard_exclusive_job_UPDATE",
	} {

		if _, err := db.Exec(
			"DROP TRIGGER IF EXISTS " + trigger,
		); err != nil {
			t.Fatal(err)
		}
	}

	_, err := db.Exec(
		"ALTER TABLE jobs DROP COLUMN inference_request",
	)
	if err != nil {
		t.Fatal(err)
	}

	oldJobID := strings.Repeat("c", 64)
	now := time.Now().Unix()

	_, err = db.Exec(`
        INSERT INTO jobs (
            id, type, status,
            worker_id, target_node_id,
            created_at, expires_at,
            runtime_id, catalog_sequence
        ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
    `,
		oldJobID,
		protocol.JobRuntimeProvision,
		protocol.JobCompleted,
		workerID,
		workerID,
		now-120,
		now+3600,
		authorizedRuntimeID,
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

	var runtimeID, status, payload string
	var sequence uint64

	err = db.QueryRow(`
        SELECT runtime_id, status,
               catalog_sequence, inference_request
        FROM jobs WHERE id = ?
    `, oldJobID).Scan(
		&runtimeID,
		&status,
		&sequence,
		&payload,
	)
	if err != nil {
		t.Fatal(err)
	}

	if runtimeID != authorizedRuntimeID ||
		status != string(protocol.JobCompleted) ||
		sequence != 1 ||
		payload != "" {
		t.Fatal("Previous runtime job modified")
	}

	t.Log("Previous runtime job preserved")
	t.Log("Repeated migration verified")

	var restoredTriggers int

	if err := db.QueryRow(`
        SELECT COUNT(*)
        FROM sqlite_master
        WHERE type = 'trigger'
        AND name IN (
            'shard_exclusive_member_insert',
            'shard_exclusive_job_INSERT',
            'shard_exclusive_job_UPDATE'
        )
    `).Scan(&restoredTriggers); err != nil {

		t.Fatal(err)
	}

	if restoredTriggers != 3 {
		t.Fatal("Sharding constraints not restored by migration")
	}

	t.Log("Sharding constraints restored successfully")

	request := &protocol.InferenceRequest{
		Prompt:        "Write a thread-safe Go cache.",
		ContextTokens: 2048,
		MaxTokens:     128,
		Temperature:   0.2,
	}

	raw, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}

	job := protocol.Job{
		ID:              strings.Repeat("d", 64),
		Type:            protocol.JobInference,
		Status:          protocol.JobQueued,
		WorkerID:        workerID,
		TargetNodeID:    workerID,
		ModelID:         "test-coder",
		CatalogSequence: 1,
	}

	_, err = db.Exec(`
        INSERT INTO jobs (
            id, type, status,
            worker_id, target_node_id,
            created_at, expires_at,
            model_id, catalog_sequence,
            inference_request
        ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
    `,
		job.ID,
		job.Type,
		job.Status,
		workerID,
		workerID,
		now,
		now+720,
		job.ModelID,
		job.CatalogSequence,
		string(raw),
	)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()

	if err := loadInferenceRequest(
		ctx, tx, &job,
	); err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(job.Inference, request) {
		t.Fatal("Persisted inference request mismatch")
	}

	t.Log("Inference request persisted and recovered")
}
