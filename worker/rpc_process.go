package main

import (
	"ai-cluster/protocol"
	"context"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
)

func startRPCParticipantProcess(
	ctx context.Context,
	dataDir string,
	runtimeID string,
	gpuUUID string,
) (*supervisedInferenceProcess, int, error) {

	if !protocol.ValidInferenceShardGPUUUID(gpuUUID) {

		return nil, 0, fmt.Errorf(
			"invalid RPC GPU identity",
		)
	}

	distribution, directory, err :=
		resolveRPCRuntime(
			ctx, dataDir, runtimeID,
		)

	if err != nil {
		return nil, 0, err
	}

	environment := append(
		runtimeProbeEnvironment(directory),
		"CUDA_DEVICE_ORDER=PCI_BUS_ID",
		"CUDA_VISIBLE_DEVICES="+gpuUUID,
		"GGML_RPC_NO_RDMA=1",
	)

	compute := runIsolatedCUDAProbeWithEnvironment(
		ctx, environment,
	)

	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}

	if !compute.CUDAInitialized ||
		compute.CUDADriverAPI <
			distribution.MinCUDADriverAPI ||
		len(compute.CUDADevices) != 1 {

		return nil, 0, fmt.Errorf(
			"RPC CUDA device validation failed",
		)
	}

	device := compute.CUDADevices[0]

	if !strings.EqualFold(device.UUID, gpuUUID) ||
		device.Index != 0 ||
		device.MemoryBytes == 0 ||
		device.ComputeMajor <
			distribution.MinComputeMajor ||
		(device.ComputeMajor >= 12 &&
			distribution.CUDAToolkit < 12080) {

		return nil, 0, fmt.Errorf(
			"incompatible RPC CUDA device",
		)
	}

	inferenceStartupGate.Lock()
	defer inferenceStartupGate.Unlock()

	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}

	port, err := allocateInferencePort()

	if err != nil {
		return nil, 0, err
	}

	args := []string{
		"--host", "127.0.0.1",
		"--port", strconv.Itoa(port),
		"--device", "CUDA0",
	}

	output := newInferenceOutputBuffer(
		128 * 1024,
	)

	process, err := startSupervisedInferenceProcess(
		ctx,
		filepath.Join(
			directory, rpcServerFilename,
		),
		directory,
		args,
		environment,
		output,
	)

	if err != nil {
		return nil, 0, err
	}

	return process, port, nil
}
