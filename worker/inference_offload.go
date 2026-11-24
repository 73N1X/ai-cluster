package main

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"time"
)

var inferenceOffloadPattern = regexp.MustCompile(
	`(?i)offloaded\s+([0-9]+)/([0-9]+)\s+layers\s+to\s+GPU`,
)

var inferenceCUDAAllocationPattern = regexp.MustCompile(
	`(?i)CUDA0\s+model buffer size\s*=\s*([0-9]+(?:\.[0-9]+)?)\s*MiB`,
)

func verifyBackendInferenceOffload(
	output *inferenceOutputBuffer,
	backend string,
) error {

	text, _ := output.Snapshot()

	matches := inferenceOffloadPattern.
		FindAllStringSubmatch(text, -1)

	if len(matches) == 0 {
		return fmt.Errorf(
			"GPU layer offloading not confirmed",
		)
	}

	last := matches[len(matches)-1]

	offloaded, err := strconv.Atoi(last[1])

	if err != nil {
		return err
	}

	total, err := strconv.Atoi(last[2])

	if err != nil {
		return err
	}

	if total <= 0 || offloaded != total {
		return fmt.Errorf(
			"incomplete GPU offloading: %d/%d layers",
			offloaded,
			total,
		)
	}

	_, err = measureBackendModelBuffer(
		output,
		backend,
	)

	return err
}

func verifyInferenceOffload(
	output *inferenceOutputBuffer,
) error {

	return verifyBackendInferenceOffload(
		output,
		"CUDA",
	)
}

func waitBackendInferenceOffload(
	ctx context.Context,
	output *inferenceOutputBuffer,
	processDone <-chan struct{},
	backend string,
) error {

	ctx, cancel := context.WithTimeout(
		ctx, 5*time.Second,
	)
	defer cancel()

	ticker := time.NewTicker(
		100 * time.Millisecond,
	)
	defer ticker.Stop()

	for {
		select {
		case <-processDone:
			return fmt.Errorf(
				"inference process exited before GPU verification; %s",
				inferenceOffloadDiagnostics(output),
			)
		default:
		}

		err := verifyBackendInferenceOffload(output, backend)

		if err == nil {
			return nil
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf(
				"%w; %s",
				err,
				inferenceOffloadDiagnostics(output),
			)

		case <-processDone:
			return fmt.Errorf(
				"inference process exited during GPU verification; %s",
				inferenceOffloadDiagnostics(output),
			)

		case <-ticker.C:
		}
	}
}

func waitInferenceOffload(
	ctx context.Context,
	output *inferenceOutputBuffer,
	processDone <-chan struct{},
) error {

	return waitBackendInferenceOffload(
		ctx,
		output,
		processDone,
		"CUDA",
	)
}
