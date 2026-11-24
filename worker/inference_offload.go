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

func verifyInferenceOffload(
	output *inferenceOutputBuffer,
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

	allocation := inferenceCUDAAllocationPattern.
		FindStringSubmatch(text)

	if len(allocation) != 2 {
		return fmt.Errorf(
			"CUDA model allocation not confirmed",
		)
	}

	memory, err := strconv.ParseFloat(
		allocation[1],
		64,
	)

	if err != nil || memory <= 0 {
		return fmt.Errorf(
			"invalid CUDA model allocation",
		)
	}

	return nil
}

func waitInferenceOffload(
	ctx context.Context,
	output *inferenceOutputBuffer,
	processDone <-chan struct{},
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

		err := verifyInferenceOffload(output)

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
