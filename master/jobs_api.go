package main

import (
	"ai-cluster/protocol"
	"encoding/json"
	"net/http"
	"time"
)

func benchmarkNodeReady(
	node *protocol.Node,
	executor bool,
) bool {
	if node == nil ||
		time.Since(node.LastSeen) > NodeTimeout ||
		node.Capabilities == nil ||
		node.Network == nil {
		return false
	}

	if !node.Capabilities.TCPBenchmark ||
		!node.Network.Connected ||
		!node.Network.BenchmarkReady ||
		!validNetworkAddress(node.Network.Address) {
		return false
	}

	if executor &&
		!node.Capabilities.RemoteBenchmark {
		return false
	}

	return true
}

func createBenchmarkJob(
	w http.ResponseWriter,
	r *http.Request,
) {
	var request struct {
		WorkerID     string `json:"worker_id"`
		TargetNodeID string `json:"target_node_id"`
	}

	r.Body = http.MaxBytesReader(w, r.Body, 4096)

	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(&request); err != nil {
		apiError(w, 400, "invalid request")
		return
	}

	if !telemetryNodeID.MatchString(request.WorkerID) ||
		!telemetryNodeID.MatchString(request.TargetNodeID) ||
		request.WorkerID == request.TargetNodeID {
		apiError(w, 400, "invalid benchmark nodes")
		return
	}

	ctx := r.Context()

	if err := expireJobs(ctx); err != nil {
		apiError(w, 500, "storage error")
		return
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		apiError(w, 500, "storage error")
		return
	}

	defer tx.Rollback()

	worker, err := loadJobNode(ctx, tx, request.WorkerID)

	if err != nil || !benchmarkNodeReady(worker, true) {
		apiError(w, 409, "executor unavailable")
		return
	}

	target, err := loadJobNode(ctx, tx, request.TargetNodeID)

	if err != nil || !benchmarkNodeReady(target, false) {
		apiError(w, 409, "target unavailable")
		return
	}

	var active int

	err = tx.QueryRowContext(ctx, `
        SELECT COUNT(*) FROM jobs
        WHERE status IN ('queued', 'dispatched', 'running')
        AND (
            worker_id IN (?, ?)
            OR target_node_id IN (?, ?)
        )
    `,
		request.WorkerID,
		request.TargetNodeID,
		request.WorkerID,
		request.TargetNodeID,
	).Scan(&active)

	if err != nil {
		apiError(w, 500, "storage error")
		return
	}

	if active != 0 {
		apiError(w, 409, "benchmark node busy")
		return
	}

	id, err := generateSecret()

	if err != nil {
		apiError(w, 500, "job generation failed")
		return
	}

	now := time.Now().UTC()

	job := protocol.Job{
		ID:           id,
		Type:         protocol.JobBenchmark,
		Status:       protocol.JobQueued,
		WorkerID:     request.WorkerID,
		TargetNodeID: request.TargetNodeID,
		CreatedAt:    now,
		ExpiresAt:    now.Add(5 * time.Minute),
	}

	_, err = tx.ExecContext(ctx, `
        INSERT INTO jobs (
            id, type, status, worker_id,
            target_node_id, created_at, expires_at
        ) VALUES (?, ?, ?, ?, ?, ?, ?)
    `,
		job.ID,
		job.Type,
		job.Status,
		job.WorkerID,
		job.TargetNodeID,
		job.CreatedAt.Unix(),
		job.ExpiresAt.Unix(),
	)

	if err != nil {
		apiError(w, 500, "job storage failed")
		return
	}

	if err := tx.Commit(); err != nil {
		apiError(w, 500, "storage error")
		return
	}

	w.Header().Set("Cache-Control", "no-store")

	respond(w, 201, job)
}

func listJobs(
	w http.ResponseWriter,
	r *http.Request,
) {
	if err := expireJobs(r.Context()); err != nil {
		apiError(w, 500, "storage error")
		return
	}

	rows, err := db.QueryContext(r.Context(), `
        SELECT id, type, status, worker_id,
               target_node_id, created_at, expires_at,
               runtime_id, catalog_sequence, model_id,
               gpu_resource_id,
 COALESCE(result, '')
        FROM jobs
        ORDER BY created_at DESC
        LIMIT 100
    `)

	if err != nil {
		apiError(w, 500, "storage error")
		return
	}

	defer rows.Close()

	type jobRecord struct {
		protocol.Job
		Result json.RawMessage `json:"result,omitempty"`
	}

	result := make([]jobRecord, 0)

	for rows.Next() {
		var record jobRecord
		var created, expires int64
		var payload string

		err := rows.Scan(
			&record.ID,
			&record.Type,
			&record.Status,
			&record.WorkerID,
			&record.TargetNodeID,
			&created,
			&expires,
			&record.RuntimeID,
			&record.CatalogSequence,
			&record.ModelID,
			&record.GPUResourceID,

			&payload,
		)

		if err != nil {
			apiError(w, 500, "storage error")
			return
		}

		record.CreatedAt = time.Unix(created, 0).UTC()
		record.ExpiresAt = time.Unix(expires, 0).UTC()

		if payload != "" {
			record.Result = json.RawMessage(payload)
		}

		result = append(result, record)
	}

	if err := rows.Err(); err != nil {
		apiError(w, 500, "storage error")
		return
	}

	w.Header().Set("Cache-Control", "no-store")

	respond(w, 200, result)
}
