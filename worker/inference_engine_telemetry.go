package main

import (
	"ai-cluster/protocol"
	"sort"
	"sync"
	"time"
)

var inferenceEngineSnapshots = struct {
	sync.RWMutex
	Entries map[string]*protocol.InferenceEngineTelemetry
}{
	Entries: make(map[string]*protocol.InferenceEngineTelemetry),
}

func snapshotInferenceEngines() []protocol.InferenceEngineTelemetry {

	inferenceEngineSnapshots.RLock()
	defer inferenceEngineSnapshots.RUnlock()

	keys := make(
		[]string, 0,
		len(inferenceEngineSnapshots.Entries),
	)

	for key := range inferenceEngineSnapshots.Entries {
		keys = append(keys, key)
	}

	sort.Strings(keys)

	var results []protocol.InferenceEngineTelemetry

	for _, key := range keys {

		result := *inferenceEngineSnapshots.Entries[key]

		if result.LastUsedAt != nil {
			lastUsed := *result.LastUsedAt
			result.LastUsedAt = &lastUsed
		}

		results = append(results, result)
	}

	return results
}

func publishInferenceEngineState(
	engine *persistentInferenceEngine,
	state protocol.InferenceEngineState,
) {
	publishGPUInferenceEngineState(
		"", engine, state,
	)
}

func publishGPUInferenceEngineState(
	resourceID string,
	engine *persistentInferenceEngine,
	state protocol.InferenceEngineState,
) {

	if engine == nil {

		inferenceEngineSnapshots.Lock()

		delete(
			inferenceEngineSnapshots.Entries,
			resourceID,
		)

		inferenceEngineSnapshots.Unlock()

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

	inferenceEngineSnapshots.Lock()

	inferenceEngineSnapshots.Entries[resourceID] = snapshot

	inferenceEngineSnapshots.Unlock()
}

func (m *inferenceEngineManager) publishState(
	engine *persistentInferenceEngine,
	state protocol.InferenceEngineState,
) {

	publishGPUInferenceEngineState(
		m.resourceID,
		engine,
		state,
	)
}
