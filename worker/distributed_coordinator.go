package main

import (
	"ai-cluster/protocol"
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

func (n *NetworkManager) executeDistributedCoordinator(
	ctx context.Context,
	dataDir string,
	job protocol.Job,
) (protocol.InferenceResult, error) {

	var result protocol.InferenceResult

	if !validDistributedInferenceAssignment(
		job, job.WorkerID,
	) ||
		job.Type != protocol.JobDistributedInference {

		return result, fmt.Errorf(
			"invalid distributed coordinator assignment",
		)
	}

	started := time.Now()

	if err := drainInferenceManagers(); err != nil {
		return result, err
	}

	plan := &job.Distributed.Plan

	resources, err :=
		resolveRequestedInferenceResources(
			ctx,
			dataDir,
			job.ModelID,
			job.CatalogSequence,
			job.RuntimeID,
			"CUDA",
		)

	if err != nil {
		return result, err
	}

	proxy, err := n.startRPCCoordinatorProxy(
		ctx,
		plan.Participant.NodeID,
		job.Distributed.Token,
	)

	if err != nil {
		return result, err
	}

	defer proxy.Close()

	port, err := allocateInferencePort()

	if err != nil {
		return result, err
	}

	apiKey, err := generateRPCSessionToken()

	if err != nil {
		return result, err
	}

	config := inferenceServerConfig{
		Port:          port,
		APIKey:        apiKey,
		ContextTokens: plan.ContextTokens,
		GPUDevice:     0,
	}

	args, environment, err :=
		buildDistributedInferenceArgs(
			resources,
			config,
			plan,
			proxy.Address(),
		)

	if err != nil {
		return result, err
	}

	compute :=
		runIsolatedCUDAProbeWithEnvironment(
			ctx, environment,
		)

	if !compute.CUDAInitialized ||
		compute.CUDADriverAPI <
			resources.Runtime.MinCUDADriverAPI ||
		len(compute.CUDADevices) != 1 ||
		!strings.EqualFold(
			compute.CUDADevices[0].UUID,
			plan.Coordinator.GPUUUID,
		) ||
		compute.CUDADevices[0].Index != 0 ||
		compute.CUDADevices[0].MemoryBytes !=
			plan.Coordinator.TotalBytes {

		return result, fmt.Errorf(
			"distributed coordinator CUDA identity mismatch",
		)
	}

	output := newInferenceOutputBuffer(
		inferenceShardingOutputLimit,
	)

	process, err :=
		startSupervisedInferenceProcess(
			ctx,
			filepath.Join(
				resources.RuntimeDirectory,
				resources.Runtime.Executables["server"],
			),
			resources.RuntimeDirectory,
			args,
			environment,
			output,
		)

	if err != nil {
		return result, err
	}

	defer func() {
		process.Stop()
		_, _ = process.Wait()
	}()

	client, err := newInferenceClient(
		port, apiKey,
	)

	if err != nil {
		return result, err
	}

	startupCtx, cancel :=
		context.WithTimeout(
			ctx, 10*time.Minute,
		)

	defer cancel()

	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	ready := false

	for !ready {

		select {

		case <-startupCtx.Done():
			return result, startupCtx.Err()

		case <-process.Done():

			exitCode, waitErr := process.Wait()

			diagnostic, _ := output.Snapshot()

			diagnostic = strings.ReplaceAll(
				diagnostic, apiKey, "[REDACTED]",
			)

			diagnostic = strings.Join(
				strings.Fields(diagnostic), " ",
			)

			if len(diagnostic) > 380 {
				diagnostic = diagnostic[len(diagnostic)-380:]
			}

			return result, fmt.Errorf(
				"distributed server exit=%d wait=%v: %s",
				exitCode, waitErr, diagnostic,
			)

		case <-proxy.done:
			return result, fmt.Errorf(
				"distributed coordinator proxy exited",
			)

		case <-ticker.C:

			ready, _ = client.health(
				startupCtx,
			)
		}
	}

	if err := client.verifyModel(
		startupCtx, job.ModelID,
	); err != nil {

		return result, err
	}

	measurement, err :=
		measureDistributedInference(
			output,
			plan,
			proxy.Address(),
		)

	if err != nil {
		return result, err
	}

	startupMS := time.Since(started).Milliseconds()

	result, err = client.complete(
		ctx,
		job.ModelID,
		job.RuntimeID,
		job.Inference,
	)

	if err != nil {
		return result, err
	}

	select {

	case <-process.Done():
		return result, fmt.Errorf(
			"distributed inference process exited unexpectedly",
		)

	default:
	}

	result.Backend = "CUDA"
	result.Distributed = measurement
	result.StartupMS = startupMS
	result.DurationMS = time.Since(started).Milliseconds()
	result.EngineAgeMS = result.DurationMS

	process.Stop()

	if _, err := process.Wait(); err != nil {
		return result, fmt.Errorf(
			"distributed coordinator cleanup failed: %w",
			err,
		)
	}

	return result, nil
}
