package main

import (
	"context"
	"errors"
	"time"
)

const elasticParticipantCleanupTimeout = 30 * time.Second

// Execute one cleanup operation within the shared deadline.
//
// Stop operations must still be scheduled if an earlier
// operation exhausted the deadline. Verification operations
// must not proceed after that deadline.
//
// A timeout never establishes cleanup confirmation.
func elasticCleanupCall(
	ctx context.Context,
	operation func() error,
	signal bool,
) error {

	if ctx == nil || operation == nil {
		return errElasticLocalCleanupUnconfirmed
	}

	if ctx.Err() != nil && !signal {

		return errors.Join(
			errElasticLocalCleanupUnconfirmed,
			ctx.Err(),
		)
	}

	result := make(chan error, 1)

	go func() {
		result <- operation()
	}()

	select {

	case err := <-result:

		if ctx.Err() != nil {

			return errors.Join(
				errElasticLocalCleanupUnconfirmed,
				err,
				ctx.Err(),
			)
		}

		return err

	case <-ctx.Done():

		return errors.Join(
			errElasticLocalCleanupUnconfirmed,
			ctx.Err(),
		)
	}
}

func elasticCleanupSignal(
	ctx context.Context,
	operation func(),
) error {

	if operation == nil {
		return errElasticLocalCleanupUnconfirmed
	}

	return elasticCleanupCall(
		ctx,
		func() error {
			operation()
			return nil
		},
		true,
	)
}

func elasticCleanupWait(
	ctx context.Context,
	done <-chan struct{},
	wait func() error,
) error {

	if ctx == nil || done == nil || wait == nil {
		return errElasticLocalCleanupUnconfirmed
	}

	select {

	case <-done:

		return elasticCleanupCall(
			ctx,
			wait,
			false,
		)

	case <-ctx.Done():

		return errors.Join(
			errElasticLocalCleanupUnconfirmed,
			ctx.Err(),
		)
	}
}
