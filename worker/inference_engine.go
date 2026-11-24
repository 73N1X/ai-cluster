package main

import (
	"ai-cluster/protocol"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"net"
	"time"
)

const inferenceStartupTimeout = 180 * time.Second
const inferenceExecutionTimeout = 5 * time.Minute
const inferenceTotalTimeout = 10 * time.Minute

func generateInferenceAPIKey() (string, error) {
	data := make([]byte, 32)

	if _, err := rand.Read(data); err != nil {
		return "", err
	}

	return hex.EncodeToString(data), nil
}

func allocateInferencePort() (int, error) {
	listener, err := net.Listen(
		"tcp4",
		"127.0.0.1:0",
	)

	if err != nil {
		return 0, err
	}

	port := listener.Addr().(*net.TCPAddr).Port

	if err := listener.Close(); err != nil {
		return 0, err
	}

	return port, nil
}

func waitInferenceReady(
	ctx context.Context,
	process *supervisedInferenceProcess,
	client *inferenceClient,
	modelID string,
) error {

	ctx, cancel := context.WithTimeout(
		ctx,
		inferenceStartupTimeout,
	)

	defer cancel()

	ticker := time.NewTicker(
		500 * time.Millisecond,
	)

	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return fmt.Errorf(
				"inference startup interrupted: %w",
				ctx.Err(),
			)

		case <-process.Done():
			code, err := process.Wait()

			return fmt.Errorf(
				"inference process exited during startup: code=%d error=%v",
				code, err,
			)

		default:
		}

		healthy, err := client.health(ctx)

		if err == nil && healthy {

			if err := client.verifyModel(
				ctx, modelID,
			); err != nil {
				return err
			}

			select {
			case <-process.Done():
				return fmt.Errorf(
					"inference process exited after readiness",
				)

			default:
				return nil
			}
		}

		select {
		case <-ctx.Done():
			return ctx.Err()

		case <-process.Done():
			code, err := process.Wait()

			return fmt.Errorf(
				"inference process exited: code=%d error=%v",
				code, err,
			)

		case <-ticker.C:
		}
	}
}

func executeInference(
	ctx context.Context,
	dataDir string,
	modelID string,
	catalogSequence uint64,
	request *protocol.InferenceRequest,
) (
	result protocol.InferenceResult,
	executionError error,
) {

	started := time.Now()

	if err := protocol.ValidateInferenceRequest(
		request,
	); err != nil {
		return result, err
	}

	ctx, cancel := context.WithTimeout(
		ctx,
		inferenceTotalTimeout,
	)

	defer cancel()

	resources, err := resolveInferenceResources(
		ctx,
		dataDir,
		modelID,
		catalogSequence,
	)

	if err != nil {
		return result, err
	}

	log.Printf(
		"Inference resources verified: model=%s | runtime=%s",
		resources.Model.ID,
		resources.Runtime.ID,
	)

	gpu, err := acquireInferenceGPU(
		ctx,
		resources,
		request.ContextTokens,
		request.GPUUUID,
	)

	if err != nil {
		return result, err
	}

	log.Printf(
		"Inference GPU selected: %s | UUID=%s | free=%d MiB | estimated=%d MiB",
		gpu.Name,
		gpu.UUID,
		gpu.FreeBytes/inferenceMiB,
		gpu.RequiredBytes/inferenceMiB,
	)

	if request.BenchmarkProfile != "" &&
		(resources.Runtime.ID != request.BenchmarkRuntimeID ||
			gpu.DriverAPI != request.BenchmarkDriverAPI) {

		return result, fmt.Errorf(
			"benchmark runtime or CUDA driver changed",
		)
	}

	port, err := allocateInferencePort()

	if err != nil {
		return result, err
	}

	apiKey, err := generateInferenceAPIKey()

	if err != nil {
		return result, err
	}

	config := inferenceServerConfig{
		Port:   port,
		APIKey: apiKey,

		ContextTokens: request.ContextTokens,

		// CUDA_VISIBLE_DEVICES isolates the physical
		// device, so llama.cpp sees it as CUDA0.
		GPUDevice: 0,
	}

	args, err := buildInferenceServerArgs(
		resources,
		config,
	)

	if err != nil {
		return result, err
	}

	environment := inferenceProcessEnvironment(
		resources.RuntimeDirectory,
		gpu,
	)

	client, err := newInferenceClient(
		port,
		apiKey,
	)

	if err != nil {
		return result, err
	}

	defer client.client.CloseIdleConnections()

	output := newInferenceOutputBuffer(
		inferenceOutputLimit,
	)

	startupStarted := time.Now()

	process, err := startSupervisedInferenceProcess(
		ctx,
		resources.ServerExecutable,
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

		select {
		case <-process.Done():
			log.Printf(
				"Inference process stopped: PID=%d",
				process.PID,
			)

		case <-time.After(15 * time.Second):
			log.Printf(
				"Inference process termination not confirmed: PID=%d",
				process.PID,
			)

			if executionError == nil {
				executionError = fmt.Errorf(
					"inference resource cleanup not confirmed",
				)
			}
		}
	}()

	log.Printf(
		"Inference process started: PID=%d | port=%d",
		process.PID,
		port,
	)

	if err := waitInferenceReady(
		ctx,
		process,
		client,
		modelID,
	); err != nil {

		return result, fmt.Errorf(
			"inference engine readiness failed: %w",
			err,
		)
	}

	startupDuration := time.Since(
		startupStarted,
	)

	log.Printf(
		"Inference engine ready: startup=%s",
		startupDuration.Round(time.Millisecond),
	)

	if err := waitInferenceOffload(ctx, output, process.Done()); err != nil {
		return result, err
	}

	modelBufferBytes, err := measureCUDAModelBuffer(output)

	if err != nil {
		return result, err
	}

	if modelBufferBytes > gpu.TotalBytes {
		return result, fmt.Errorf("CUDA model allocation exceeds device capacity")
	}

	kvBufferBytes, computeBufferBytes, err :=
		measureAdditionalCUDABuffers(output)

	if err != nil {
		return result, err
	}

	if modelBufferBytes+kvBufferBytes+
		computeBufferBytes > gpu.TotalBytes {

		return result, fmt.Errorf(
			"CUDA buffer allocations exceed device capacity",
		)
	}

	generationCtx, generationCancel :=
		context.WithTimeout(
			ctx,
			inferenceExecutionTimeout,
		)

	defer generationCancel()

	result, err = client.complete(
		generationCtx,
		modelID,
		resources.Runtime.ID,
		request,
	)

	if err != nil {
		return result, err
	}

	result.StartupMS =
		startupDuration.Milliseconds()

	result.CUDAModelBufferBytes = modelBufferBytes
	result.CUDAKVBufferBytes = kvBufferBytes
	result.CUDAComputeBufferBytes = computeBufferBytes

	result.GPUUUID = gpu.UUID
	result.CUDADriverAPI = gpu.DriverAPI
	result.VRAMTotalBytes = gpu.TotalBytes
	result.VRAMFreeBeforeBytes = gpu.FreeBytes
	result.VRAMEstimatedBytes = gpu.RequiredBytes
	result.ModelCatalogSequence = catalogSequence

	result.DurationMS =
		time.Since(started).Milliseconds()

	log.Printf(
		"Inference completed: model=%s | GPU=%s | tokens=%d | tokens_per_second=%.2f | duration=%dms",
		modelID,
		gpu.Name,
		result.GeneratedTokens,
		result.TokensPerSecond,
		result.DurationMS,
	)

	return result, nil
}
