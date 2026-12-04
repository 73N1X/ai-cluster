package main

import (
	"fmt"
	"math"
	"strconv"
)

func measureCUDAModelBuffer(
	output *inferenceOutputBuffer,
) (uint64, error) {

	text, _ := output.Snapshot()

	matches := inferenceCUDAAllocationPattern.
		FindAllStringSubmatch(text, -1)

	if len(matches) == 0 {
		return 0, fmt.Errorf(
			"CUDA model buffer measurement unavailable",
		)
	}

	// With fitting disabled and one isolated GPU,
	// the final model allocation is the relevant one.
	last := matches[len(matches)-1]

	mib, err := strconv.ParseFloat(last[1], 64)

	if err != nil ||
		math.IsNaN(mib) ||
		math.IsInf(mib, 0) ||
		mib <= 0 ||
		mib > 16*1024*1024 {

		return 0, fmt.Errorf(
			"invalid CUDA model allocation measurement",
		)
	}

	return uint64(
		math.Round(mib * float64(inferenceMiB)),
	), nil
}
