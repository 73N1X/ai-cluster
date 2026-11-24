package main

import (
	"ai-cluster/protocol"
	"sync/atomic"
	"time"
)

var inferenceEngineSnapshot atomic.Pointer[protocol.InferenceEngineTelemetry]

func snapshotInferenceEngines() []protocol.InferenceEngineTelemetry {
	snapshot := inferenceEngineSnapshot.Load()

	if snapshot == nil {
		return nil
	}

	result := *snapshot

	if result.LastUsedAt != nil {
		lastUsed := *result.LastUsedAt
		result.LastUsedAt = &lastUsed
	}

	return []protocol.InferenceEngineTelemetry{result}
}

func publishInferenceEngineState(
	engine *persistentInferenceEngine,
	state protocol.InferenceEngineState,
) {
	if engine == nil {
		inferenceEngineSnapshot.Store(nil)
		return
	}

	snapshot := &protocol.InferenceEngineTelemetry{
		State: state,

		Backend: effectiveInferenceBackend(engine.gpu.Backend),

		GPUUUID:   engine.key.GPUUUID,
		RuntimeID: engine.key.RuntimeID,
		ModelID:   engine.key.ModelID,

		CatalogSequence: engine.key.CatalogSequence,

		ContextTokens: engine.key.ContextTokens,

		ModelBufferBytes:   engine.modelBufferBytes,
		KVBufferBytes:      engine.kvBufferBytes,
		ComputeBufferBytes: engine.computeBufferBytes,

		CompletedRequests: engine.completedRequests,
		ReusedRequests:    engine.reusedRequests,

		CreatedAt: engine.createdAt.UTC(),
		UpdatedAt: time.Now().UTC(),
	}

	if engine.process != nil {
		snapshot.PID = engine.process.PID
	}

	if !engine.lastUsed.IsZero() {
		lastUsed := engine.lastUsed.UTC()
		snapshot.LastUsedAt = &lastUsed
	}

	inferenceEngineSnapshot.Store(snapshot)
}
