package main

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
)

var inferenceKVAllocationPattern = regexp.MustCompile(
	`(?i)CUDA0\s+KV buffer size\s*=\s*([0-9]+(?:\.[0-9]+)?)\s*MiB`,
)

var inferenceComputeAllocationPattern = regexp.MustCompile(
	`(?i)CUDA0\s+compute buffer size\s*=\s*([0-9]+(?:\.[0-9]+)?)\s*MiB`,
)

func measureOptionalCUDABuffer(
	text string,
	pattern *regexp.Regexp,
) (uint64, error) {

	matches := pattern.FindAllStringSubmatch(text, -1)

	if len(matches) == 0 {
		// Missing measurement is not proof of zero allocation.
		return 0, nil
	}

	last := matches[len(matches)-1]

	mib, err := strconv.ParseFloat(last[1], 64)

	if err != nil ||
		math.IsNaN(mib) ||
		math.IsInf(mib, 0) ||
		mib < 0 ||
		mib > 16*1024*1024 {

		return 0, fmt.Errorf(
			"invalid CUDA buffer measurement",
		)
	}

	return uint64(
		math.Round(mib * float64(inferenceMiB)),
	), nil
}

func measureAdditionalCUDABuffers(
	output *inferenceOutputBuffer,
) (uint64, uint64, error) {

	text, _ := output.Snapshot()

	kv, err := measureOptionalCUDABuffer(
		text,
		inferenceKVAllocationPattern,
	)

	if err != nil {
		return 0, 0, err
	}

	compute, err := measureOptionalCUDABuffer(
		text,
		inferenceComputeAllocationPattern,
	)

	if err != nil {
		return 0, 0, err
	}

	return kv, compute, nil
}
