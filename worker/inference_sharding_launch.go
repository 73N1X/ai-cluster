package main

import (
	"ai-cluster/protocol"
	"fmt"
)

func buildShardedInferenceServerArgs(
	resources *inferenceResources,
	config inferenceServerConfig,
	plan *protocol.InferenceShardPlan,
) ([]string, []string, error) {

	if resources == nil ||
		resources.Runtime == nil ||
		resources.Model == nil ||
		resources.Runtime.Backend != "CUDA" {

		return nil, nil, fmt.Errorf(
			"invalid sharded runtime resources",
		)
	}

	if err := protocol.ValidateInferenceShardPlan(
		plan,
	); err != nil {

		return nil, nil, err
	}

	if config.ContextTokens != plan.ContextTokens ||
		resources.Model.DownloadBytes <= 0 ||
		uint64(resources.Model.DownloadBytes) !=
			plan.ModelBytes {

		return nil, nil, fmt.Errorf(
			"sharded server configuration mismatch",
		)
	}

	shard, err := buildInferenceShardingConfig(
		plan,
	)

	if err != nil {
		return nil, nil, err
	}

	config.GPUDevice = 0

	original, err := buildInferenceServerArgs(
		resources, config,
	)

	if err != nil {
		return nil, nil, err
	}

	args := make(
		[]string, 0, len(original)+6,
	)

	removed := make(map[string]int)

	for i := 0; i < len(original); i++ {

		argument := original[i]

		switch argument {

		case "--verbosity",
			"--device",
			"--split-mode",
			"--tensor-split",
			"--main-gpu",
			"--n-gpu-layers",
			"--gpu-layers",
			"--fit":

			if i+1 >= len(original) {

				return nil, nil, fmt.Errorf(
					"invalid existing GPU argument",
				)
			}

			removed[argument]++
			i++

		default:

			args = append(args, argument)
		}
	}

	if removed["--device"] != 1 ||
		removed["--n-gpu-layers"] != 1 ||
		removed["--fit"] != 1 {

		return nil, nil, fmt.Errorf(
			"unexpected inference argument layout",
		)
	}

	args = append(
		args,
		shard.Arguments()...,
	)

	args = append(
		args,
		"--verbosity", "5",
		"--no-warmup",
		"--no-cache-prompt",
		"--cache-ram", "0",
		"--no-cache-idle-slots",
		"--cache-reuse", "0",
	)

	environment := runtimeProbeEnvironment(
		resources.RuntimeDirectory,
	)

	environment = append(
		environment,
		"CUDA_DEVICE_ORDER=PCI_BUS_ID",
		"CUDA_VISIBLE_DEVICES="+
			shard.VisibleDevices,
	)

	return args, environment, nil
}
