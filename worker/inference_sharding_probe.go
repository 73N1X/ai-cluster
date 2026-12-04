package main

import (
	"ai-cluster/protocol"
	"context"
)

func verifyShardedCUDAEnvironment(
	ctx context.Context,
	environment []string,
	plan *protocol.InferenceShardPlan,
) error {

	if err := ctx.Err(); err != nil {
		return err
	}

	compute := runIsolatedCUDAProbeWithEnvironment(
		ctx,
		environment,
	)

	if err := ctx.Err(); err != nil {
		return err
	}

	return verifyMaskedCUDAInventory(
		&compute,
		plan,
	)
}
