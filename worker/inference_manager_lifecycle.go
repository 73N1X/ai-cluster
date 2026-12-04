package main

import (
	"context"
	"errors"
	"fmt"
)

var residentGPUManagers *inferenceGPUManagerRegistry

func initializeInferenceManagers(
	ctx context.Context,
) {

	residentInference.root = ctx

	residentGPUManagers =
		newInferenceGPUManagerRegistry(ctx)
}

func drainInferenceManagers() error {

	var failures []error

	if err := residentInference.Close(); err != nil {

		failures = append(
			failures, err,
		)
	}

	if residentGPUManagers != nil {

		if err := residentGPUManagers.Drain(); err != nil {

			failures = append(
				failures, err,
			)
		}
	}

	return errors.Join(failures...)
}

func shutdownInferenceManagers() error {

	var failures []error

	if err := residentInference.Close(); err != nil {

		failures = append(
			failures, err,
		)
	}

	if residentGPUManagers != nil {

		if err := residentGPUManagers.Close(); err != nil {

			failures = append(
				failures, err,
			)
		}
	}

	return errors.Join(failures...)
}

func inferenceManagerForResource(
	resourceID string,
) (*inferenceEngineManager, error) {

	if resourceID == "" {
		return &residentInference, nil
	}

	if residentGPUManagers == nil {
		return nil, fmt.Errorf(
			"physical GPU manager registry unavailable",
		)
	}

	return residentGPUManagers.Manager(
		resourceID,
	)
}

// The caller must hold the appropriate maintenance gate.
func prepareInferenceJobManager(
	resourceID string,
) (*inferenceEngineManager, error) {

	if resourceID == "" {

		if residentGPUManagers != nil {

			if err := residentGPUManagers.Drain(); err != nil {
				return nil, err
			}
		}

	} else {

		if err := residentInference.Close(); err != nil {
			return nil, err
		}
	}

	return inferenceManagerForResource(
		resourceID,
	)
}
