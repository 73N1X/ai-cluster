package main

import (
	"ai-cluster/protocol"
	"fmt"
	"math"
	"regexp"
	"strconv"
)

type inferenceShardBuffers struct {
	ModelBytes   uint64
	KVBytes      uint64
	ComputeBytes uint64
}

var shardBufferPattern = regexp.MustCompile(
	`\bCUDA([0-9]+)\s+(model|KV|compute)\s+buffer size\s*=\s*([0-9]+(?:\.[0-9]+)?)\s*MiB`,
)

func parseCUDAInferenceShardBuffers(
	text string,
	deviceCount int,
) ([]inferenceShardBuffers, error) {

	if deviceCount < 2 ||
		deviceCount > protocol.MaxInferenceShardDevices {

		return nil, fmt.Errorf("invalid shard device count")
	}

	buffers := make(
		[]inferenceShardBuffers,
		deviceCount,
	)

	seen := make(map[string]bool)

	matches := shardBufferPattern.FindAllStringSubmatch(
		text, -1,
	)

	for _, match := range matches {

		device, err := strconv.Atoi(match[1])

		if err != nil ||
			device < 0 ||
			device >= deviceCount {

			return nil, fmt.Errorf(
				"unexpected CUDA buffer device",
			)
		}

		kind := match[2]

		key := fmt.Sprintf(
			"%d/%s", device, kind,
		)

		if seen[key] {

			return nil, fmt.Errorf(
				"ambiguous CUDA buffer measurement: %s",
				key,
			)
		}

		seen[key] = true

		mib, err := strconv.ParseFloat(match[3], 64)

		if err != nil ||
			math.IsNaN(mib) ||
			math.IsInf(mib, 0) ||
			mib <= 0 ||
			mib > 16*1024*1024 {

			return nil, fmt.Errorf(
				"invalid CUDA buffer size",
			)
		}

		size := uint64(
			math.Ceil(mib * float64(inferenceMiB)),
		)

		switch kind {

		case "model":
			buffers[device].ModelBytes = size

		case "KV":
			buffers[device].KVBytes = size

		case "compute":
			buffers[device].ComputeBytes = size
		}
	}

	for i, buffer := range buffers {

		if buffer.ModelBytes == 0 ||
			buffer.KVBytes == 0 ||
			buffer.ComputeBytes == 0 {

			return nil, fmt.Errorf(
				"incomplete CUDA%d buffer inventory", i,
			)
		}
	}

	return buffers, nil
}
