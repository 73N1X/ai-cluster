package main

import (
	"ai-cluster/protocol"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
)

func loadInferenceRequest(
	ctx context.Context,
	tx *sql.Tx,
	job *protocol.Job,
) error {

	if job.Type != protocol.JobInference {
		return nil
	}

	var payload string

	err := tx.QueryRowContext(
		ctx,
		`SELECT inference_request
         FROM jobs WHERE id = ?`,
		job.ID,
	).Scan(&payload)

	if err != nil {
		return err
	}

	if len(payload) == 0 ||
		len(payload) > protocol.MaxInferenceRequestJSONBytes {
		return fmt.Errorf(
			"invalid stored inference request",
		)
	}

	var request protocol.InferenceRequest

	if err := json.Unmarshal(
		[]byte(payload), &request,
	); err != nil {
		return err
	}

	if err := protocol.ValidateInferenceRequest(
		&request,
	); err != nil {
		return err
	}

	job.Inference = &request

	return nil
}
