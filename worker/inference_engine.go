package main

import (
	"ai-cluster/protocol"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"sync"
	"time"
)

// Serialize process startup to avoid internal
// collisions between dynamically allocated ports.
var inferenceStartupGate sync.Mutex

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
) (protocol.InferenceResult, error) {

	return residentInference.Execute(
		ctx,
		dataDir,
		modelID,
		catalogSequence,
		request,
	)
}

func (m *inferenceEngineManager) Execute(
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

	if request != nil &&
		(len(request.ShardGPUUUIDs) != 0 ||
			request.ShardPlan != nil) {

		return result, fmt.Errorf(
			"sharded request requires dedicated execution path",
		)
	}

	if err := protocol.ValidateInferenceRequest(
		request,
	); err != nil {
		return result, err
	}

	ctx, cancel := context.WithTimeout(
		ctx, inferenceTotalTimeout,
	)
	defer cancel()

	m.mu.Lock()
	defer m.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return result, err
	}

	m.invalidateTimerLocked()

	persistent := request.BenchmarkProfile == "" &&
		m.root != nil &&
		m.root.Err() == nil

	reused := persistent &&
		m.canReuseLocked(
			ctx,
			dataDir,
			modelID,
			catalogSequence,
			request,
		)

	if !reused {
		if err := m.closeLocked(); err != nil {
			return result, err
		}

		resources, err := resolveRequestedInferenceResources(
			ctx,
			dataDir,
			modelID,
			catalogSequence,
			request.RuntimeID,
			request.Backend,
		)

		if err != nil {
			return result, err
		}

		if resources.Runtime.Backend == "Vulkan" &&
			request.Backend != "Vulkan" {

			return result, fmt.Errorf(
				"explicit Vulkan backend assignment required",
			)
		}

		gpu, err := acquireInferenceGPU(
			ctx,
			resources,
			request.ContextTokens,
			request.GPUUUID,
		)

		if err != nil {
			return result, err
		}

		if request.BenchmarkProfile != "" {

			if resources.Runtime.ID != request.BenchmarkRuntimeID ||
				gpu.DriverAPI != request.BenchmarkDriverAPI ||
				effectiveInferenceBackend(gpu.Backend) !=
					effectiveInferenceBackend(request.Backend) {

				return result, fmt.Errorf(
					"benchmark runtime or backend identity changed",
				)
			}

			if request.Backend == "Vulkan" &&
				(gpu.VulkanDriverUUID != request.BenchmarkVulkanDriverUUID ||
					gpu.VulkanDriverVersion != request.BenchmarkVulkanDriverVersion) {

				return result, fmt.Errorf(
					"benchmark Vulkan driver identity changed",
				)
			}
		}

		engineCtx := ctx

		if persistent {
			engineCtx = m.root
		}

		engine, err := m.startInferenceEngine(
			ctx,
			engineCtx,
			resources,
			gpu,
			dataDir,
			catalogSequence,
			request,
		)

		// Preserve ownership even if startup cleanup failed.
		m.engine = engine

		if err != nil {
			if cleanupErr := m.closeLocked(); cleanupErr != nil {
				log.Printf("Engine startup cleanup: %v", cleanupErr)
			}

			return result, err
		}

		log.Printf(
			"Inference engine COLD: PID=%d | GPU=%s",
			engine.process.PID,
			engine.gpu.UUID,
		)
	} else {
		log.Printf(
			"Inference engine WARM: PID=%d | GPU=%s",
			m.engine.process.PID,
			m.engine.gpu.UUID,
		)
	}

	engine := m.engine

	m.publishState(
		engine,
		protocol.InferenceEngineBusy,
	)

	retainEngine := false

	defer func() {
		if !retainEngine ||
			!persistent ||
			!engine.alive() ||
			ctx.Err() != nil ||
			m.root.Err() != nil {

			if err := m.closeLocked(); err != nil {
				if executionError == nil {
					executionError = err
				}
			}

			return
		}

		engine.lastUsed = time.Now()

		m.publishState(
			engine,
			protocol.InferenceEngineIdle,
		)

		m.armIdleTimerLocked()

	}()

	generationCtx, generationCancel :=
		context.WithTimeout(
			ctx,
			inferenceExecutionTimeout,
		)

	defer generationCancel()

	result, err := engine.client.complete(
		generationCtx,
		modelID,
		engine.key.RuntimeID,
		request,
	)

	if err != nil {

		if errors.Is(err, errNativeContextExceeded) &&
			persistent &&
			engine.alive() &&
			ctx.Err() == nil {

			healthy, healthErr := engine.client.health(ctx)

			if healthErr == nil && healthy {

				if cleanupErr := engine.client.clearRequestState(ctx); cleanupErr == nil {

					retainEngine = true

					log.Print(
						"Inference context rejected; healthy engine retained",
					)
				}
			}
		}

		return result, err
	}

	if persistent {
		if err := engine.client.clearRequestState(ctx); err != nil {
			return result, fmt.Errorf(
				"inference context isolation failed: %w",
				err,
			)
		}
	}

	result.EngineReused = reused

	result.EngineAgeMS = time.Since(
		engine.createdAt,
	).Milliseconds()

	if reused {
		result.StartupMS = 0
	} else {
		result.StartupMS = engine.startupMS
	}

	switch engine.gpu.Backend {

	case "CUDA", "":

		result.CUDAModelBufferBytes =
			engine.modelBufferBytes

		result.CUDAKVBufferBytes =
			engine.kvBufferBytes

		result.CUDAComputeBufferBytes =
			engine.computeBufferBytes

		result.CUDADriverAPI =
			engine.gpu.DriverAPI

	case "Vulkan":

		result.Backend = "Vulkan"

		result.VulkanAPIVersion =
			uint32(engine.gpu.DriverAPI)

		result.VulkanDriverVersion =
			engine.gpu.VulkanDriverVersion

		result.VulkanDriverUUID =
			engine.gpu.VulkanDriverUUID

		result.VulkanModelBufferBytes =
			engine.modelBufferBytes

		result.VulkanKVBufferBytes =
			engine.kvBufferBytes

		result.VulkanComputeBufferBytes =
			engine.computeBufferBytes
	}

	result.GPUUUID = engine.gpu.UUID

	result.VRAMTotalBytes = engine.gpu.TotalBytes
	result.VRAMFreeBeforeBytes = engine.gpu.FreeBytes
	result.VRAMEstimatedBytes = engine.gpu.RequiredBytes
	result.ModelCatalogSequence = catalogSequence

	result.DurationMS = time.Since(started).Milliseconds()

	log.Printf(
		"Inference completed: model=%s | PID=%d | reused=%t | tokens=%d | tokens_per_second=%.2f | duration=%dms",
		modelID,
		engine.process.PID,
		reused,
		result.GeneratedTokens,
		result.TokensPerSecond,
		result.DurationMS,
	)

	engine.completedRequests++

	if reused {
		engine.reusedRequests++
	}

	retainEngine = true

	return result, nil
}

func startInferenceEngine(
	ctx context.Context,
	engineCtx context.Context,
	resources *inferenceResources,
	gpu *inferenceGPUSelection,
	dataDir string,
	catalogSequence uint64,
	request *protocol.InferenceRequest,
) (*persistentInferenceEngine, error) {

	return residentInference.startInferenceEngine(
		ctx,
		engineCtx,
		resources,
		gpu,
		dataDir,
		catalogSequence,
		request,
	)
}

func (m *inferenceEngineManager) startInferenceEngine(
	ctx context.Context,
	engineCtx context.Context,
	resources *inferenceResources,
	gpu *inferenceGPUSelection,
	dataDir string,
	catalogSequence uint64,
	request *protocol.InferenceRequest,
) (
	startedEngine *persistentInferenceEngine,
	startError error,
) {
	if err := m.verifyGPUResource(gpu); err != nil {
		return nil, err
	}

	modelID := resources.Model.ID

	engineCtx, cancel := context.WithCancel(engineCtx)

	engine := &persistentInferenceEngine{
		key: inferenceEngineKey{
			DataDir:         dataDir,
			ModelID:         modelID,
			CatalogSequence: catalogSequence,
			RuntimeID:       resources.Runtime.ID,
			GPUUUID:         gpu.UUID,
			ContextTokens:   request.ContextTokens,
		},

		cancel:    cancel,
		createdAt: time.Now(),
		gpu:       *gpu,
	}

	defer func() {
		if startError != nil {

			m.publishState(
				engine,
				protocol.InferenceEngineFailed,
			)

			if err := engine.close(); err != nil {
				log.Printf("Engine startup cleanup: %v", err)
				startedEngine = engine
			}
		}
	}()

	m.publishState(
		engine,
		protocol.InferenceEngineLoading,
	)

	var vulkanIdentity string

	if gpu.Backend == "Vulkan" {

		identity, valid :=
			selectedVulkanExecutionIdentity(gpu)

		if !valid {
			return nil, fmt.Errorf(
				"Vulkan GPU physical identity unavailable",
			)
		}

		vulkanIdentity = identity
	}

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
		return nil, err
	}

	if request.BenchmarkProfile == "" {
		slotDirectory, err := os.MkdirTemp(
			"", "ai-cluster-slots-*",
		)

		if err != nil {
			return nil, fmt.Errorf(
				"create inference slot directory: %w",
				err,
			)
		}

		engine.slotDirectory = slotDirectory

		args = append(args,
			"--slot-save-path", slotDirectory,

			"--no-cache-prompt",
			"--cache-ram", "0",
			"--no-cache-idle-slots",
			"--cache-reuse", "0",
			"--slots",
		)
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
		return nil, err
	}

	engine.client = client

	output := newInferenceOutputBuffer(
		inferenceOutputLimit,
	)

	startupStarted := time.Now()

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

		return nil, fmt.Errorf(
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

	if err := waitBackendInferenceOffload(ctx, output, process.Done(), gpu.Backend); err != nil {
		return nil, err
	}

	if gpu.Backend == "Vulkan" {

		if err := verifyVulkanProcessIdentity(
			output,
			vulkanIdentity,
		); err != nil {
			return nil, err
		}

		log.Printf(
			"Vulkan physical device verified: UUID=%s identity=%s",
			gpu.UUID,
			vulkanIdentity,
		)
	}

	modelBufferBytes, err := measureBackendModelBuffer(output, gpu.Backend)

	if err != nil {
		return nil, err
	}

	if modelBufferBytes > gpu.TotalBytes {
		return nil, fmt.Errorf("GPU model allocation exceeds device capacity")
	}

	kvBufferBytes, computeBufferBytes, err :=
		measureBackendAdditionalBuffers(output, gpu.Backend)

	if err != nil {
		return nil, err
	}

	if modelBufferBytes+kvBufferBytes+
		computeBufferBytes > gpu.TotalBytes {

		return nil, fmt.Errorf(
			"GPU buffer allocations exceed device capacity",
		)
	}

	if request.BenchmarkProfile == "" {
		if err := engine.client.clearRequestState(ctx); err != nil {
			return nil, fmt.Errorf(
				"inference isolation preflight failed: %w",
				err,
			)
		}

		log.Print("Inference isolation preflight verified")
	}

	engine.modelBufferBytes = modelBufferBytes
	engine.kvBufferBytes = kvBufferBytes
	engine.computeBufferBytes = computeBufferBytes
	engine.startupMS = startupDuration.Milliseconds()
	engine.lastUsed = time.Now()

	return engine, nil
}
