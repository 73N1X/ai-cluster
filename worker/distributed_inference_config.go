package main

import (
	"ai-cluster/protocol"
	"fmt"
	"net"
	"strconv"
)

func buildDistributedInferenceArgs(
	resources *inferenceResources,
	config inferenceServerConfig,
	plan *protocol.DistributedInferencePlan,
	endpoint string,
) ([]string, []string, error) {

	if err := protocol.ValidateDistributedInferencePlan(
		plan,
	); err != nil {
		return nil, nil, err
	}

	if resources == nil ||
		resources.Runtime == nil ||
		resources.Model == nil ||
		!runtimeSupportsRPC(resources.Runtime) ||
		resources.Runtime.ID != plan.RuntimeID ||
		uint64(resources.Model.DownloadBytes) !=
			plan.ModelBytes ||
		config.ContextTokens != plan.ContextTokens {

		return nil, nil, fmt.Errorf(
			"distributed runtime or model mismatch",
		)
	}

	host, port, err := net.SplitHostPort(endpoint)

	if err != nil || host != "127.0.0.1" {
		return nil, nil, fmt.Errorf(
			"invalid local RPC endpoint",
		)
	}

	number, err := strconv.Atoi(port)

	if err != nil ||
		number < 1024 ||
		number > 65535 {

		return nil, nil, fmt.Errorf(
			"invalid local RPC port",
		)
	}

	config.GPUDevice = 0

	args, err := buildInferenceServerArgs(
		resources, config,
	)

	if err != nil {
		return nil, nil, err
	}

	for i := 0; i+1 < len(args); i += 2 {

		switch args[i] {

		case "--device":
			args[i+1] = "CUDA0,RPC0"

		case "--verbosity":
			args[i+1] = "5"

		case "--no-context-shift", "--jinja":
			i--
		}
	}

	args = append(
		[]string{"--rpc", endpoint},
		args...,
	)

	split := "1,1"

	if plan.CoordinatorShareBPS != 0 {

		share := uint64(plan.CoordinatorShareBPS)

		split = strconv.FormatUint(share, 10) +
			"," +
			strconv.FormatUint(10000-share, 10)
	}

	args = append(
		args,

		"--split-mode", "layer",
		"--tensor-split", split,

		"--no-warmup",
		"--no-cache-prompt",
		"--cache-ram", "0",
		"--no-cache-idle-slots",
		"--cache-reuse", "0",
	)

	environment := append(
		runtimeProbeEnvironment(
			resources.RuntimeDirectory,
		),
		"CUDA_DEVICE_ORDER=PCI_BUS_ID",
		"CUDA_VISIBLE_DEVICES="+
			plan.Coordinator.GPUUUID,
		"GGML_RPC_NO_RDMA=1",
	)

	return args, environment, nil
}
