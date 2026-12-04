package main

import (
	"context"
	"errors"
	"fmt"
	"time"
)

var errInferenceProcessCleanupUnconfirmed = errors.New("inference process tree cleanup unconfirmed")

// The caller must retain ownership of the OS process
// group until verification completes.
//
// An unsuccessful query is never interpreted as zero
// active processes.
func confirmInferenceProcessGroupEmpty(
	ctx context.Context,
	terminate func() error,
	activeProcesses func() (uint32, error),
	interval time.Duration,
) error {

	if ctx == nil ||
		terminate == nil ||
		activeProcesses == nil ||
		interval <= 0 {

		return errInferenceProcessCleanupUnconfirmed
	}

	if err := ctx.Err(); err != nil {

		return errors.Join(
			errInferenceProcessCleanupUnconfirmed,
			err,
		)
	}

	count, err := activeProcesses()

	if err != nil {

		// Request termination even if accounting failed,
		// but never claim that cleanup was confirmed.
		return errors.Join(
			errInferenceProcessCleanupUnconfirmed,
			err,
			terminate(),
		)
	}

	if count == 0 {
		return nil
	}

	if err := terminate(); err != nil {

		return errors.Join(
			errInferenceProcessCleanupUnconfirmed,
			err,
		)
	}

	ticker := time.NewTicker(interval)

	defer ticker.Stop()

	for {

		if err := ctx.Err(); err != nil {

			return errors.Join(
				errInferenceProcessCleanupUnconfirmed,
				err,
			)
		}

		count, err = activeProcesses()

		if err != nil {

			return errors.Join(
				errInferenceProcessCleanupUnconfirmed,
				err,
			)
		}

		if count == 0 {
			return nil
		}

		select {

		case <-ctx.Done():

			return errors.Join(
				errInferenceProcessCleanupUnconfirmed,
				fmt.Errorf(
					"%d processes remain active: %w",
					count,
					ctx.Err(),
				),
			)

		case <-ticker.C:
		}
	}
}
