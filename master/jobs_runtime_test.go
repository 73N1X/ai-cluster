package main

import (
	"ai-cluster/protocol"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestRuntimeJobLifecycle(t *testing.T) {
	setupRuntimeTestCatalog(t)

	setupJobTest(t)

	ctx := context.Background()

	id := strings.Repeat("a", 32)
	token := strings.Repeat("c", 64)

	node := insertJobTestNode(
		t, id, token, "100.64.0.1",
	)

	node.OS = "windows"
	node.Arch = "amd64"
	node.Capabilities.RuntimeProvision = true

	node.Compute = &protocol.ComputeTelemetry{
		CUDAInitialized: true,
		CUDADriverAPI:   13050,
		DiskFreeBytes:   100 * 1024 * 1024 * 1024,
		DiskTotalBytes:  200 * 1024 * 1024 * 1024,
		MeasuredAt:      time.Now().UTC(),

		CUDADevices: []protocol.CUDADevice{
			{
				Index:        0,
				Name:         "RTX 5070 Ti",
				UUID:         "GPU-12345678-1234-1234-1234-123456789abc",
				ComputeMajor: 12,
				MemoryBytes:  16 * 1024 * 1024 * 1024,
			},
		},
	}

	persistNode := func() {
		payload, err := json.Marshal(node)

		if err != nil {
			t.Fatal(err)
		}

		_, err = db.Exec(
			"UPDATE nodes SET payload = ? WHERE id = ?",
			string(payload), id,
		)

		if err != nil {
			t.Fatal(err)
		}
	}

	persistNode()

	request := map[string]any{
		"worker_id":        id,
		"runtime_id":       authorizedRuntimeID,
		"catalog_sequence": authorizedRuntimeCatalogSequence,
	}

	// Older CUDA API must be rejected by current policy.
	node.Compute.CUDADriverAPI = 13040
	persistNode()

	response := jobTestRequest(
		t, createRuntimeJob, "", request,
	)

	if response.Code != 409 {
		t.Fatal("Ineligible CUDA driver accepted")
	}

	node.Compute.CUDADriverAPI = 13050
	persistNode()

	// Unauthorized runtime.
	request["runtime_id"] = "unknown-runtime"

	response = jobTestRequest(
		t, createRuntimeJob, "", request,
	)

	if response.Code != 400 {
		t.Fatal("Unauthorized runtime accepted")
	}

	request["runtime_id"] = authorizedRuntimeID

	response = jobTestRequest(
		t, createRuntimeJob, "", request,
	)

	if response.Code != 201 {
		t.Fatalf(
			"Runtime job creation failed: %d %s",
			response.Code,
			response.Body.String(),
		)
	}

	var job protocol.Job

	if err := json.Unmarshal(
		response.Body.Bytes(), &job,
	); err != nil {
		t.Fatal(err)
	}

	if job.Type != protocol.JobRuntimeProvision ||
		job.TargetNodeID != id ||
		job.RuntimeID != authorizedRuntimeID ||
		job.CatalogSequence != 1 {
		t.Fatal("Invalid runtime job")
	}

	if job.ExpiresAt.Sub(job.CreatedAt) !=
		runtimeJobTimeout {
		t.Fatal("Invalid runtime deadline")
	}

	// Same worker cannot receive overlapping jobs.
	response = jobTestRequest(
		t, createRuntimeJob, "", request,
	)

	if response.Code != 409 {
		t.Fatal("Overlapping runtime job accepted")
	}

	delivered, err := dispatchJob(
		ctx, node, hashSecret(token),
	)

	if err != nil ||
		delivered == nil ||
		delivered.ID != job.ID ||
		delivered.CatalogSequence != 1 {
		t.Fatalf("Runtime dispatch failed: %v", err)
	}

	running := protocol.JobResult{
		JobID:  job.ID,
		Status: protocol.JobRunning,
	}

	response = jobTestRequest(
		t, submitJobResult, token, running,
	)

	if response.Code != 200 {
		t.Fatalf(
			"Runtime start rejected: %s",
			response.Body.String(),
		)
	}

	result := protocol.JobResult{
		JobID:  job.ID,
		Status: protocol.JobCompleted,

		Runtime: &protocol.RuntimeProvisionResult{
			RuntimeID:       authorizedRuntimeID,
			CatalogSequence: 1,
			Installed:       true,
			Ready:           true,
			Devices: []string{
				"CUDA0: NVIDIA GeForce RTX 5070 Ti",
			},
			DurationMS: 120000,
		},
	}

	// Incorrect catalog sequence.
	result.Runtime.CatalogSequence = 2

	response = jobTestRequest(
		t, submitJobResult, token, result,
	)

	if response.Code != 400 {
		t.Fatal("Incorrect catalog sequence accepted")
	}

	result.Runtime.CatalogSequence = 1

	// Incomplete installation.
	result.Runtime.Ready = false

	response = jobTestRequest(
		t, submitJobResult, token, result,
	)

	if response.Code != 400 {
		t.Fatal("Incomplete runtime result accepted")
	}

	result.Runtime.Ready = true

	response = jobTestRequest(
		t, submitJobResult, token, result,
	)

	if response.Code != 200 {
		t.Fatalf(
			"Runtime completion rejected: %s",
			response.Body.String(),
		)
	}

	// Identical result must be idempotent.
	response = jobTestRequest(
		t, submitJobResult, token, result,
	)

	if response.Code != 200 {
		t.Fatal("Repeated runtime result rejected")
	}

	var status string

	if err := db.QueryRow(
		"SELECT status FROM jobs WHERE id = ?",
		job.ID,
	).Scan(&status); err != nil {
		t.Fatal(err)
	}

	if status != "completed" {
		t.Fatal("Runtime job was not finalized")
	}

	t.Log("Runtime provisioning lifecycle validated")
	t.Log("Driver compatibility policy validated")
	t.Log("Runtime authorization validated")
	t.Log("Catalog sequence validation passed")
	t.Log("Result idempotency validated")
}
