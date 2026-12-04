package main

import (
	"ai-cluster/protocol"
	"context"
	"fmt"
	"time"
)

func waitCUDAInferenceShardMeasurements(
	ctx context.Context,
	output *inferenceOutputBuffer,
	done <-chan struct{},
	plan *protocol.InferenceShardPlan,
	devices []protocol.InferenceShardDevice,
) ([]protocol.InferenceShardMeasurement, error) {

	if output == nil || done == nil {
		return nil, fmt.Errorf(
			"missing sharded process state",
		)
	}

	if err := protocol.ValidateInferenceShardInventory(
		plan, devices,
	); err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(
		ctx, 5*time.Second,
	)

	defer cancel()

	ticker := time.NewTicker(
		100 * time.Millisecond,
	)

	defer ticker.Stop()

	var lastError error

	for {

		select {

		case <-done:
			return nil, fmt.Errorf(
				"sharded process exited during validation",
			)

		case <-ctx.Done():
			return nil, fmt.Errorf(
				"shard measurement validation interrupted: %w; last error: %v",
				ctx.Err(),
				lastError,
			)

		default:
		}

		_, truncated := output.Snapshot()

		if truncated {
			return nil, fmt.Errorf(
				"sharding startup output truncated",
			)
		}

		measurements, err :=
			measureCUDAInferenceShards(
				output,
				plan,
				devices,
			)

		if err == nil {

			select {

			case <-done:
				return nil, fmt.Errorf(
					"sharded process exited",
				)

			default:
				return measurements, nil
			}
		}

		lastError = err

		select {

		case <-done:
			return nil, fmt.Errorf(
				"sharded process exited",
			)

		case <-ctx.Done():
			return nil, fmt.Errorf(
				"shard measurement timeout: %w; last error: %v",
				ctx.Err(),
				lastError,
			)

		case <-ticker.C:
		}
	}
}
