package main

import (
	"context"
	"time"
)

const (
	modelRecoveryRetryInterval = 5 * time.Second
	modelHealthRefreshInterval = 10 * time.Minute
)

func modelHealthInterval(recovered bool) time.Duration {

	if !recovered {
		return modelRecoveryRetryInterval
	}

	return modelHealthRefreshInterval
}

func runModelHealthLoop(
	ctx context.Context,
	dataDir string,
) {

	for ctx.Err() == nil {

		refreshModelHealth(ctx, dataDir)

		if ctx.Err() != nil {
			return
		}

		timer := time.NewTimer(
			modelHealthInterval(
				modelRecoveryComplete.Load(),
			),
		)

		select {
		case <-ctx.Done():
			timer.Stop()
			return

		case <-timer.C:
		}
	}
}
