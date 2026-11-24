package main

import (
	"ai-cluster/protocol"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"time"
)

const cudaProbeArgument = "--internal-cuda-probe"

const computeProbeTimeout = 15 * time.Second

func handleComputeProbeMode() bool {

	if len(os.Args) == 2 &&
		os.Args[1] == vulkanProbeArgument {

		result := probeVulkan()

		result.MeasuredAt = time.Now().UTC()

		if err := json.NewEncoder(os.Stdout).Encode(result); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}

		return true
	}

	if len(os.Args) != 2 ||
		os.Args[1] != cudaProbeArgument {
		return false
	}

	result := probeCUDA()

	result.MeasuredAt = time.Now().UTC()

	if err := json.NewEncoder(os.Stdout).Encode(result); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	return true
}

func runIsolatedCUDAProbe(
	ctx context.Context,
) protocol.ComputeTelemetry {

	return runIsolatedCUDAProbeWithEnvironment(
		ctx, nil,
	)
}

func runIsolatedCUDAProbeWithEnvironment(
	ctx context.Context,
	environment []string,
) protocol.ComputeTelemetry {
	result := protocol.ComputeTelemetry{
		MeasuredAt: time.Now().UTC(),
	}

	executable, err := os.Executable()

	if err != nil {
		result.Error = err.Error()
		return result
	}

	ctx, cancel := context.WithTimeout(
		ctx, computeProbeTimeout,
	)
	defer cancel()

	cmd := exec.CommandContext(
		ctx,
		executable,
		cudaProbeArgument,
	)

	if environment != nil {
		cmd.Env = environment
	}

	cmd.WaitDelay = 2 * time.Second

	configureProbeProcess(cmd)

	output, err := cmd.Output()

	if ctx.Err() != nil {
		result.Error = fmt.Sprintf(
			"CUDA probe interrupted: %v",
			ctx.Err(),
		)

		return result
	}

	if err != nil {
		result.Error = fmt.Sprintf(
			"CUDA probe process failed: %v",
			err,
		)

		return result
	}

	if len(output) > 64*1024 {
		result.Error = "CUDA probe response too large"
		return result
	}

	var detected protocol.ComputeTelemetry

	if err := json.Unmarshal(output, &detected); err != nil {
		result.Error = fmt.Sprintf(
			"Invalid CUDA probe response: %v",
			err,
		)

		return result
	}

	return detected
}

func appendComputeError(
	result *protocol.ComputeTelemetry,
	message string,
) {
	if result.Error != "" {
		result.Error += "; "
	}

	result.Error += message
}
