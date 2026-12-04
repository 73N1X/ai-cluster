package main

import (
	"ai-cluster/protocol"
	"context"
	"database/sql"
	"fmt"
)

func validateDistributedCoordinatorResult(
	ctx context.Context,
	tx *sql.Tx,
	job *protocol.Job,
	result *protocol.JobResult,
) error {

	if result == nil ||
		result.JobID != job.ID ||
		result.Status != protocol.JobCompleted ||
		result.Error != "" ||
		result.Inference == nil ||
		result.Runtime != nil ||
		result.Model != nil ||
		result.Throughput != nil {

		return fmt.Errorf(
			"invalid distributed coordinator result",
		)
	}

	session, err := loadDistributedInferenceSession(
		ctx, tx, job,
	)

	if err != nil {
		return err
	}

	output := result.Inference

	if output.Backend != "CUDA" ||
		output.RuntimeID != session.Plan.RuntimeID ||
		output.GPUUUID != "" ||
		output.EngineReused ||
		output.StartupMS <= 0 ||
		output.ShardPlan != nil ||
		len(output.ShardMeasurements) != 0 {

		return fmt.Errorf(
			"invalid distributed inference identity",
		)
	}

	if err := protocol.ValidateDistributedInferenceMeasurement(
		&session.Plan,
		output.Distributed,
	); err != nil {

		return err
	}

	// Reuse the existing text, token, timing and
	// inference-result validation.
	compatibleJob := *job

	compatibleJob.Type = protocol.JobInference
	compatibleJob.Inference = session.Request

	compatibleResult := *result
	compatibleOutput := *output

	compatibleOutput.Distributed = nil

	compatibleResult.Inference = &compatibleOutput

	return validateInferenceJobResult(
		&compatibleJob,
		&compatibleResult,
	)
}
