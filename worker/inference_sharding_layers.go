package main

import (
	"ai-cluster/protocol"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var shardLayerPattern = regexp.MustCompile(
	`(?m)load_tensors:\s+layer\s+([0-9]+)\s+assigned to device\s+([^,\s]+),`,
)

var shardOffloadPattern = regexp.MustCompile(
	`offloaded\s+([0-9]+)/([0-9]+)\s+layers to GPU`,
)

func parseCUDAInferenceShardLayers(
	text string,
	deviceCount int,
) ([]int, error) {

	if deviceCount < 2 ||
		deviceCount > protocol.MaxInferenceShardDevices {

		return nil, fmt.Errorf("invalid shard device count")
	}

	offloads := shardOffloadPattern.FindAllStringSubmatch(
		text, -1,
	)

	if len(offloads) != 1 {
		return nil, fmt.Errorf(
			"missing or ambiguous shard offload report",
		)
	}

	loaded, err := strconv.Atoi(offloads[0][1])

	if err != nil {
		return nil, err
	}

	total, err := strconv.Atoi(offloads[0][2])

	if err != nil ||
		total <= 0 ||
		total > 65536 ||
		loaded != total {

		return nil, fmt.Errorf(
			"incomplete shard GPU offloading",
		)
	}

	matches := shardLayerPattern.FindAllStringSubmatch(
		text, -1,
	)

	if len(matches) != total {

		return nil, fmt.Errorf(
			"incomplete layer assignment inventory",
		)
	}

	counts := make([]int, deviceCount)
	seen := make(map[int]bool)

	for _, match := range matches {

		layer, err := strconv.Atoi(match[1])

		if err != nil ||
			layer < 0 ||
			layer >= total ||
			seen[layer] {

			return nil, fmt.Errorf(
				"invalid or duplicate model layer",
			)
		}

		seen[layer] = true

		if !strings.HasPrefix(match[2], "CUDA") {

			return nil, fmt.Errorf(
				"unexpected layer device: %s",
				match[2],
			)
		}

		device, err := strconv.Atoi(
			strings.TrimPrefix(match[2], "CUDA"),
		)

		if err != nil ||
			device < 0 ||
			device >= deviceCount ||
			match[2] != fmt.Sprintf("CUDA%d", device) {

			return nil, fmt.Errorf(
				"unauthorized shard device",
			)
		}

		counts[device]++
	}

	for i, count := range counts {

		if count == 0 {

			return nil, fmt.Errorf(
				"CUDA%d received no model layers", i,
			)
		}
	}

	return counts, nil
}
