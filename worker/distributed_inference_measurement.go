package main

import (
	"ai-cluster/protocol"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

var distributedModelBufferPattern = regexp.MustCompile(
	`(?m)(CUDA0|RPC0\[[^\]\r\n]+\])\s+model\s+buffer size\s*=\s*([0-9]+(?:\.[0-9]+)?)\s*MiB`,
)

func measureDistributedInference(
	output *inferenceOutputBuffer,
	plan *protocol.DistributedInferencePlan,
	endpoint string,
) (*protocol.DistributedInferenceMeasurement, error) {

	text, truncated := output.Snapshot()

	if truncated {
		return nil, fmt.Errorf(
			"distributed inference output truncated",
		)
	}

	remoteDevice := "RPC0[" + endpoint + "]"

	normalized := strings.ReplaceAll(
		text,
		remoteDevice+",",
		"RPC0,",
	)

	normalized = strings.ReplaceAll(
		normalized,
		"assigned to device RPC0,",
		"assigned to device CUDA1,",
	)

	layers, err := parseCUDAInferenceShardLayers(
		normalized,
		2,
	)

	if err != nil {
		return nil, err
	}

	measurement :=
		&protocol.DistributedInferenceMeasurement{

			CoordinatorLayers: layers[0],
			ParticipantLayers: layers[1],
		}

	seen := make(map[string]bool)

	matches :=
		distributedModelBufferPattern.FindAllStringSubmatch(
			text, -1,
		)

	for _, match := range matches {

		name := match[1]

		if seen[name] {
			return nil, fmt.Errorf(
				"ambiguous distributed model buffer",
			)
		}

		seen[name] = true

		mib, err := strconv.ParseFloat(
			match[2], 64,
		)

		if err != nil ||
			math.IsNaN(mib) ||
			math.IsInf(mib, 0) ||
			mib <= 0 ||
			mib > 16*1024*1024 {

			return nil, fmt.Errorf(
				"invalid distributed model buffer",
			)
		}

		bytes := uint64(
			math.Ceil(mib * 1024 * 1024),
		)

		switch name {

		case "CUDA0":
			measurement.CoordinatorModelBytes =
				bytes

		case remoteDevice:
			measurement.ParticipantModelBytes =
				bytes

		default:
			return nil, fmt.Errorf(
				"unexpected RPC buffer identity",
			)
		}
	}

	if err := protocol.ValidateDistributedInferenceMeasurement(
		plan, measurement,
	); err != nil {
		return nil, err
	}

	return measurement, nil
}
