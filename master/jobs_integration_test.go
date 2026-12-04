package main

import (
	"ai-cluster/protocol"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func setupJobTest(t *testing.T) {
	t.Helper()

	previous := db

	t.Setenv(
		"CLUSTER_DB",
		filepath.Join(t.TempDir(), "jobs.db"),
	)

	if err := initStorage(); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		db.Close()
		db = previous
	})

	if err := initJobStorage(); err != nil {
		t.Fatal(err)
	}
}

func insertJobTestNode(
	t *testing.T,
	id, credential, address string,
) protocol.Node {
	t.Helper()

	now := time.Now().UTC()

	node := protocol.Node{
		ID:         id,
		Hostname:   id,
		Version:    "0.4.11-dev",
		Available:  true,
		Registered: now,
		LastSeen:   now,

		Capabilities: &protocol.WorkerCapabilities{
			ProtocolVersion: 1,
			PrivateNetwork:  true,
			TCPBenchmark:    true,
			RemoteBenchmark: true,
		},

		Network: &protocol.NetworkTelemetry{
			Connected:      true,
			Address:        address,
			BenchmarkReady: true,
			UpdatedAt:      now,
		},
	}

	payload, err := json.Marshal(node)
	if err != nil {
		t.Fatal(err)
	}

	_, err = db.Exec(`
        INSERT INTO nodes (
            id, payload, credential_hash,
            registered_at, last_seen, revoked
        ) VALUES (?, ?, ?, ?, ?, 0)
    `,
		id,
		string(payload),
		hashSecret(credential),
		now.Unix(),
		now.Unix(),
	)

	if err != nil {
		t.Fatal(err)
	}

	return node
}

func jobTestRequest(
	t *testing.T,
	handler http.HandlerFunc,
	credential string,
	payload any,
) *httptest.ResponseRecorder {
	t.Helper()

	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(
		http.MethodPost,
		"/test",
		bytes.NewReader(data),
	)

	req.Header.Set(
		"Content-Type",
		"application/json",
	)

	req.Header.Set(
		"Authorization",
		"Bearer "+credential,
	)

	recorder := httptest.NewRecorder()

	handler(recorder, req)

	return recorder
}

func TestJobLifecycle(t *testing.T) {
	setupJobTest(t)

	ctx := context.Background()

	workerID := strings.Repeat("a", 32)
	targetID := strings.Repeat("b", 32)

	workerToken := strings.Repeat("c", 64)
	targetToken := strings.Repeat("d", 64)

	worker := insertJobTestNode(
		t, workerID, workerToken, "100.64.0.1",
	)

	target := insertJobTestNode(
		t, targetID, targetToken, "100.64.0.2",
	)

	request := map[string]string{
		"worker_id":      workerID,
		"target_node_id": targetID,
	}

	response := jobTestRequest(
		t, createBenchmarkJob, "", request,
	)

	if response.Code != 201 {
		t.Fatalf(
			"Create failed: %d %s",
			response.Code, response.Body.String(),
		)
	}

	var job protocol.Job

	if err := json.Unmarshal(
		response.Body.Bytes(), &job,
	); err != nil {
		t.Fatal(err)
	}

	if job.Status != protocol.JobQueued {
		t.Fatal("Expected queued job")
	}

	// Prevent overlapping benchmarks.
	response = jobTestRequest(
		t, createBenchmarkJob, "", request,
	)

	if response.Code != 409 {
		t.Fatal("Overlapping benchmark accepted")
	}

	reverse := map[string]string{
		"worker_id":      targetID,
		"target_node_id": workerID,
	}

	response = jobTestRequest(
		t, createBenchmarkJob, "", reverse,
	)

	if response.Code != 409 {
		t.Fatal("Reverse overlapping benchmark accepted")
	}

	// Dispatch to the assigned worker.
	delivered, err := dispatchJob(
		ctx, worker, hashSecret(workerToken),
	)

	if err != nil {
		t.Fatal(err)
	}

	if delivered == nil ||
		delivered.ID != job.ID ||
		delivered.Status != protocol.JobDispatched {
		t.Fatal("Invalid dispatched job")
	}

	// Lost heartbeat response must not create a new job.
	repeated, err := dispatchJob(
		ctx, worker, hashSecret(workerToken),
	)

	if err != nil {
		t.Fatal(err)
	}

	if repeated == nil || repeated.ID != job.ID {
		t.Fatal("Dispatch was not idempotent")
	}

	foreign, err := dispatchJob(
		ctx, target, hashSecret(targetToken),
	)

	if err != nil {
		t.Fatal(err)
	}

	if foreign != nil {
		t.Fatal("Job dispatched to foreign worker")
	}

	running := protocol.JobResult{
		JobID:  job.ID,
		Status: protocol.JobRunning,
	}

	// Foreign credentials must be rejected.
	response = jobTestRequest(
		t, submitJobResult, targetToken, running,
	)

	if response.Code != 404 {
		t.Fatal("Foreign worker modified job")
	}

	response = jobTestRequest(
		t, submitJobResult, workerToken, running,
	)

	if response.Code != 200 {
		t.Fatalf(
			"Running failed: %s",
			response.Body.String(),
		)
	}

	// Running jobs must not be dispatched again.
	delivered, err = dispatchJob(
		ctx, worker, hashSecret(workerToken),
	)

	if err != nil {
		t.Fatal(err)
	}

	if delivered != nil {
		t.Fatal("Running job dispatched again")
	}

	transfer := protocol.TransferMeasurement{
		Bytes:      8 * 1024 * 1024,
		DurationMS: 8000,
		Mbps:       8.388608,
		Completed:  true,
	}

	result := protocol.JobResult{
		JobID:  job.ID,
		Status: protocol.JobCompleted,

		Throughput: &protocol.ThroughputMeasurement{
			NodeID:     targetID,
			Address:    "100.64.0.2",
			Upload:     transfer,
			Download:   transfer,
			MeasuredAt: time.Now().UTC(),
		},
	}

	response = jobTestRequest(
		t, submitJobResult, workerToken, result,
	)

	if response.Code != 200 {
		t.Fatalf(
			"Completion failed: %s",
			response.Body.String(),
		)
	}

	// Identical result delivery must be accepted.
	response = jobTestRequest(
		t, submitJobResult, workerToken, result,
	)

	if response.Code != 200 {
		t.Fatal("Identical result rejected")
	}

	// Conflicting terminal results must be rejected.
	result.Throughput.Upload.Mbps = 100

	response = jobTestRequest(
		t, submitJobResult, workerToken, result,
	)

	if response.Code != 409 {
		t.Fatal("Finalized job was modified")
	}

	var status string
	var stored string

	err = db.QueryRow(`
        SELECT status, result
        FROM jobs WHERE id = ?
    `, job.ID).Scan(&status, &stored)

	if err != nil {
		t.Fatal(err)
	}

	if status != "completed" || stored == "" {
		t.Fatal("Completed result not persisted")
	}

	// Both nodes become available again.
	response = jobTestRequest(
		t, createBenchmarkJob, "", reverse,
	)

	if response.Code != 201 {
		t.Fatal("Completed job retained node reservation")
	}
}

func TestJobExpiration(t *testing.T) {
	setupJobTest(t)

	workerID := strings.Repeat("a", 32)
	targetID := strings.Repeat("b", 32)

	insertJobTestNode(
		t, workerID, strings.Repeat("c", 64),
		"100.64.0.1",
	)

	insertJobTestNode(
		t, targetID, strings.Repeat("d", 64),
		"100.64.0.2",
	)

	now := time.Now().Unix()
	id := strings.Repeat("e", 64)

	_, err := db.Exec(`
        INSERT INTO jobs (
            id, type, status, worker_id,
            target_node_id, created_at, expires_at
        ) VALUES (?, ?, ?, ?, ?, ?, ?)
    `,
		id, "benchmark_tcp", "running",
		workerID, targetID,
		now-600, now-300,
	)

	if err != nil {
		t.Fatal(err)
	}

	if err := expireJobs(
		context.Background(),
	); err != nil {
		t.Fatal(err)
	}

	var status string

	err = db.QueryRow(`
        SELECT status FROM jobs WHERE id = ?
    `, id).Scan(&status)

	if err != nil {
		t.Fatal(err)
	}

	if status != "expired" {
		t.Fatal("Expired job remained active")
	}
}
