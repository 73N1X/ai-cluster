package main

import (
	"ai-cluster/protocol"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestProvisioningSharedConcurrency(t *testing.T) {
	setupJobTest(t)
	setupRuntimeTestCatalog(t)
	setupModelTestCatalog(t)

	t.Setenv(
		"CLUSTER_AUTO_MODEL",
		masterModelCatalog.Models[0].ID,
	)

	ctx := context.Background()

	ids := make([]string, 6)

	for i := range ids {
		id := fmt.Sprintf("%032x", i+1)

		ids[i] = id

		node := insertJobTestNode(
			t,
			id,
			strings.Repeat(
				fmt.Sprintf("%x", i+1), 64,
			),
			fmt.Sprintf("100.64.0.%d", i+1),
		)

		node.OS = "windows"
		node.Arch = "amd64"

		node.Capabilities.RuntimeProvision = true
		node.Capabilities.ModelProvision = true

		now := time.Now().UTC()

		node.Compute = &protocol.ComputeTelemetry{
			CUDAInitialized: true,
			CUDADriverAPI:   13050,
			MeasuredAt:      now,

			DiskFreeBytes:  100 * 1024 * 1024 * 1024,
			DiskTotalBytes: 200 * 1024 * 1024 * 1024,

			CUDADevices: []protocol.CUDADevice{
				{
					Index:        0,
					Name:         "Test CUDA GPU",
					UUID:         "GPU-12345678-1234-1234-1234-123456789abc",
					ComputeMajor: 12,
					MemoryBytes:  16 * 1024 * 1024 * 1024,
				},
			},
		}

		if i >= 2 {
			node.Compute.RuntimeReady = true
			node.Compute.RuntimeID = authorizedRuntimeID
			node.Compute.RuntimeVersion = "b12674"
			node.Compute.RuntimeMeasuredAt = &now
		}

		raw, err := json.Marshal(node)

		if err != nil {
			t.Fatal(err)
		}

		_, err = db.Exec(
			"UPDATE nodes SET payload = ? WHERE id = ?",
			string(raw), id,
		)

		if err != nil {
			t.Fatal(err)
		}
	}

	for i := 0; i < 2; i++ {
		job, err := scheduleRuntimeProvision(
			ctx, ids[i],
		)

		if err != nil || job == nil {
			t.Fatal("Runtime scheduling failed", err)
		}
	}

	for i := 2; i < 4; i++ {
		job, err := scheduleModelProvision(
			ctx, ids[i],
		)

		if err != nil || job == nil {
			t.Fatal("Model scheduling failed", err)
		}
	}

	for i := 4; i < 6; i++ {
		job, err := scheduleModelProvision(
			ctx, ids[i],
		)

		if err != nil || job != nil {
			t.Fatal("Global concurrency limit exceeded")
		}
	}

	t.Log("Two runtime jobs and two model jobs queued")
	t.Log("Shared concurrency limit enforced")

	_, err := db.Exec(`
        UPDATE jobs
        SET status = 'completed', finished_at = ?
        WHERE worker_id = ?
    `, time.Now().Unix(), ids[0])

	if err != nil {
		t.Fatal(err)
	}

	job, err := scheduleModelProvision(
		ctx, ids[4],
	)

	if err != nil || job == nil {
		t.Fatal("Released slot not reused", err)
	}

	t.Log("Released provisioning slot reused")

	job, err = scheduleModelProvision(
		ctx, ids[5],
	)

	if err != nil || job != nil {
		t.Fatal("Concurrency limit exceeded after reuse")
	}
}

func TestPersistentProvisioningRetry(t *testing.T) {
	setupJobTest(t)
	setupRuntimeTestCatalog(t)

	ctx := context.Background()

	id := strings.Repeat("a", 32)

	insertJobTestNode(
		t,
		id,
		strings.Repeat("b", 64),
		"100.64.0.1",
	)

	now := time.Now().Unix()

	_, err := db.Exec(`
        INSERT INTO jobs (
            id, type, status, worker_id,
            target_node_id, created_at,
            expires_at, finished_at,
            runtime_id, catalog_sequence
        ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
    `,
		strings.Repeat("c", 64),
		"runtime_provision",
		"failed",
		id,
		id,
		now-120,
		now+3600,
		now,
		authorizedRuntimeID,
		1,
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

		allowed, err := runtimeProvisioningRetryAllowed(
			ctx,
			tx,
			id,
			authorizedRuntimeID,
			1,
		)

		if err != nil || allowed != expected {
			t.Fatal("Unexpected retry authorization", allowed, err)
		}
	}

	check(false)

	t.Log("Immediate retry rejected")

	_, err = db.Exec(`
        UPDATE jobs
        SET finished_at = ?
        WHERE worker_id = ?
    `, now-61, id)

	if err != nil {
		t.Fatal(err)
	}

	check(true)

	t.Log("Retry permitted after persistent backoff")
}
