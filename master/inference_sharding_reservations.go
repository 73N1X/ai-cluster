package main

import (
	"ai-cluster/protocol"
	"context"
	"database/sql"
	"fmt"
	"slices"
)

func verifyInferenceShardReservations(
	ctx context.Context,
	tx *sql.Tx,
	job *protocol.Job,
) error {

	if job == nil ||
		job.Type != protocol.JobInference ||
		job.Inference == nil ||
		job.Inference.ShardPlan == nil {

		return fmt.Errorf(
			"missing inference shard assignment",
		)
	}

	expected, err := protocol.InferenceShardResources(
		job.Inference.ShardPlan,
	)

	if err != nil {
		return err
	}

	if job.GPUResourceID != expected[0] {

		return fmt.Errorf(
			"invalid primary shard reservation",
		)
	}

	stored, err := loadReservedGPUResources(
		ctx,
		tx,
		job.ID,
		job.GPUResourceID,
	)

	if err != nil {
		return err
	}

	if !slices.Equal(expected, stored) {

		return fmt.Errorf(
			"stored GPU reservations do not match shard plan",
		)
	}

	return nil
}
