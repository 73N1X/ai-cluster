package main

import (
	"ai-cluster/protocol"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
)

type distributedInferenceSession struct {
	Plan protocol.DistributedInferencePlan `json:"plan"`

	Request *protocol.InferenceRequest `json:"request"`

	Token string `json:"token"`
}

func initDistributedInferenceStorage() error {

	_, err := db.Exec(`
        CREATE TABLE IF NOT EXISTS distributed_inference_sessions (
            job_id TEXT PRIMARY KEY,

            payload TEXT NOT NULL,

            participant_state TEXT NOT NULL DEFAULT 'queued'
                CHECK (
                    participant_state IN (
                        'queued',
                        'dispatched',
                        'ready',
                        'stopped',
                        'failed'
                    )
                ),

            stop_requested INTEGER NOT NULL DEFAULT 0
                CHECK (stop_requested IN (0, 1)),

            coordinator_result TEXT NOT NULL DEFAULT '',

            FOREIGN KEY(job_id)
                REFERENCES jobs(id)
                ON DELETE CASCADE
        )
    `)

	return err
}

func validateDistributedInferenceSession(
	job *protocol.Job,
	session *distributedInferenceSession,
) error {

	if job == nil ||
		session == nil ||
		job.Type != protocol.JobDistributedInference ||
		job.WorkerID != session.Plan.Coordinator.NodeID ||
		job.TargetNodeID != session.Plan.Participant.NodeID ||
		job.RuntimeID != session.Plan.RuntimeID ||
		job.ModelID == "" ||
		job.CatalogSequence == 0 ||
		job.GPUResourceID != "" ||
		!protocol.ValidDistributedInferenceToken(
			session.Token,
		) {

		return fmt.Errorf(
			"invalid distributed session identity",
		)
	}

	if err := protocol.ValidateDistributedInferencePlan(
		&session.Plan,
	); err != nil {

		return err
	}

	if session.Request == nil ||
		session.Request.ContextTokens !=
			session.Plan.ContextTokens ||
		session.Request.Backend != "" ||
		session.Request.RuntimeID != "" ||
		session.Request.GPUUUID != "" ||
		session.Request.BenchmarkProfile != "" ||
		session.Request.ShardPlan != nil ||
		len(session.Request.ShardGPUUUIDs) != 0 {

		return fmt.Errorf(
			"invalid distributed inference request",
		)
	}

	return protocol.ValidateInferenceRequest(
		session.Request,
	)
}

func storeDistributedInferenceSession(
	ctx context.Context,
	tx *sql.Tx,
	job *protocol.Job,
	session *distributedInferenceSession,
) error {

	if err := validateDistributedInferenceSession(
		job, session,
	); err != nil {

		return err
	}

	payload, err := json.Marshal(session)

	if err != nil {
		return err
	}

	if len(payload) > 32768 {
		return fmt.Errorf(
			"distributed session exceeds storage limit",
		)
	}

	_, err = tx.ExecContext(ctx, `
        INSERT INTO distributed_inference_sessions (
            job_id, payload
        ) VALUES (?, ?)
    `, job.ID, string(payload))

	return err
}

func loadDistributedInferenceSession(
	ctx context.Context,
	tx *sql.Tx,
	job *protocol.Job,
) (*distributedInferenceSession, error) {

	var payload string

	err := tx.QueryRowContext(ctx, `
        SELECT payload
        FROM distributed_inference_sessions
        WHERE job_id = ?
    `, job.ID).Scan(&payload)

	if err != nil {
		return nil, err
	}

	if len(payload) > 32768 {
		return nil, fmt.Errorf(
			"invalid distributed session size",
		)
	}

	var session distributedInferenceSession

	if err := json.Unmarshal(
		[]byte(payload), &session,
	); err != nil {

		return nil, err
	}

	if err := validateDistributedInferenceSession(
		job, &session,
	); err != nil {

		return nil, err
	}

	return &session, nil
}
