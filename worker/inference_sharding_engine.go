package main

import (
	"ai-cluster/protocol"
	"context"
	"errors"
	"fmt"
	"log"
	"time"
)

// The caller must hold the exclusive maintenance gate.
// The legacy manager retains ownership if cleanup fails.
func executeShardedInference(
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

	if request.ShardPlan == nil {
		return result, fmt.Errorf(
			"missing authorized shard plan",
		)
	}

	plan := request.ShardPlan

	ctx, cancel := context.WithTimeout(
		ctx, inferenceTotalTimeout,
	)

	defer cancel()

	// No individual engine may retain memory while
	// the first sharded implementation is executing.
	if err := drainInferenceManagers(); err != nil {
		return result, err
	}

	m := &residentInference

	m.mu.Lock()
	defer m.mu.Unlock()

	if m.engine != nil {
		return result, fmt.Errorf(
			"previous inference process still owned",
		)
	}

	if err := ctx.Err(); err != nil {
		return result, err
	}

	m.invalidateTimerLocked()

	resources, err := resolveRequestedInferenceResources(
		ctx,
		dataDir,
		modelID,
		catalogSequence,
		request.RuntimeID,
		"CUDA",
	)

	if err != nil {
		return result, err
	}

	devices, driverAPI, err :=
		acquireInferenceShardDevices(
			ctx, resources, plan,
		)

	if err != nil {
		return result, err
	}

	engineCtx, engineCancel :=
		context.WithCancel(ctx)

	engine := &persistentInferenceEngine{
		key: inferenceEngineKey{
			DataDir:         dataDir,
			ModelID:         modelID,
			CatalogSequence: catalogSequence,
			RuntimeID:       resources.Runtime.ID,
			ContextTokens:   request.ContextTokens,
		},

		cancel:    engineCancel,
		createdAt: time.Now(),
	}

	// Assign ownership before launching the process.
	m.engine = engine

	defer func() {

		if err := m.closeLocked(); err != nil {

			executionError = errors.Join(
				executionError, err,
			)

			result = protocol.InferenceResult{}

			log.Printf(
				"Sharded engine cleanup failed: %v",
				err,
			)
		}
	}()

	measurements, err := startShardedInferenceProcess(
		ctx,
		engineCtx,
		engine,
		resources,
		plan,
		devices,
	)

	if err != nil {
		return result, err
	}

	generationCtx, generationCancel :=
		context.WithTimeout(
			ctx,
			inferenceExecutionTimeout,
		)

	defer generationCancel()

	result, err = engine.client.complete(
		generationCtx,
		modelID,
		resources.Runtime.ID,
		request,
	)

	if err != nil {
		return result, err
	}

	if !engine.alive() {
		return result, fmt.Errorf(
			"sharded inference process exited",
		)
	}

	result.Backend = "CUDA"
	result.ShardPlan = plan
	result.ShardMeasurements = measurements

	result.CUDADriverAPI = driverAPI
	result.ModelCatalogSequence = catalogSequence
	result.EngineReused = false
	result.StartupMS = engine.startupMS

	result.EngineAgeMS =
		time.Since(engine.createdAt).Milliseconds()

	result.VRAMEstimatedBytes =
		plan.TotalRequiredBytes

	for _, measurement := range measurements {

		result.VRAMTotalBytes +=
			measurement.TotalBytes

		result.VRAMFreeBeforeBytes +=
			measurement.FreeBeforeBytes

		result.CUDAModelBufferBytes +=
			measurement.ModelBufferBytes

		result.CUDAKVBufferBytes +=
			measurement.KVBufferBytes

		result.CUDAComputeBufferBytes +=
			measurement.ComputeBufferBytes
	}

	result.DurationMS =
		time.Since(started).Milliseconds()

	log.Printf(
		"Sharded inference generated: model=%s | PID=%d | GPUs=%d | tokens=%d",
		modelID,
		engine.process.PID,
		len(measurements),
		result.GeneratedTokens,
	)

	return result, nil
}

func startShardedInferenceProcess(
	ctx context.Context,
	engineCtx context.Context,
	engine *persistentInferenceEngine,
	resources *inferenceResources,
	plan *protocol.InferenceShardPlan,
	devices []protocol.InferenceShardDevice,
) ([]protocol.InferenceShardMeasurement, error) {

	inferenceStartupGate.Lock()
	defer inferenceStartupGate.Unlock()

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	port, err := allocateInferencePort()

	if err != nil {
		return nil, err
	}

	apiKey, err := generateInferenceAPIKey()

	if err != nil {
		return nil, err
	}

	config := inferenceServerConfig{
		Port:          port,
		APIKey:        apiKey,
		ContextTokens: plan.ContextTokens,
		GPUDevice:     0,
	}

	args, environment, err :=
		buildShardedInferenceServerArgs(
			resources, config, plan,
		)

	if err != nil {
		return nil, err
	}

	if err := verifyShardedCUDAEnvironment(
		ctx, environment, plan,
	); err != nil {
		return nil, err
	}

	client, err := newInferenceClient(
		port, apiKey,
	)

	if err != nil {
		return nil, err
	}

	engine.client = client

	output := newInferenceOutputBuffer(
		inferenceShardingOutputLimit,
	)

	startup := time.Now()

	process, err := startSupervisedInferenceProcess(
		engineCtx,
		resources.ServerExecutable,
		resources.RuntimeDirectory,
		args,
		environment,
		output,
	)

	if err != nil {
		return nil, err
	}

	engine.process = process

	log.Printf(
		"Sharded inference process started: PID=%d | GPUs=%d",
		process.PID,
		len(devices),
	)

	if err := waitInferenceReady(
		ctx,
		process,
		client,
		resources.Model.ID,
	); err != nil {

		return nil, err
	}

	measurements, err := waitCUDAInferenceShardMeasurements(
		ctx,
		output,
		process.Done(),
		plan,
		devices,
	)

	if err != nil {
		return nil, err
	}

	if !engine.alive() {
		return nil, fmt.Errorf(
			"sharded process exited after validation",
		)
	}

	engine.startupMS =
		time.Since(startup).Milliseconds()

	log.Printf(
		"Sharded inference engine ready: PID=%d | GPUs=%d | startup=%dms",
		process.PID,
		len(measurements),
		engine.startupMS,
	)

	return measurements, nil
}
