package main

import (
	"ai-cluster/protocol"
	"testing"
	"time"
)

func TestInferenceEngineTelemetry(t *testing.T) {
	t.Cleanup(func() {
		publishInferenceEngineState(nil, "")
	})

	now := time.Now()

	engine := &persistentInferenceEngine{
		key: inferenceEngineKey{
			ModelID:         "test-model",
			RuntimeID:       "test-runtime",
			GPUUUID:         "GPU-11111111-1111-1111-1111-111111111111",
			CatalogSequence: 1,
			ContextTokens:   1024,
		},

		createdAt: now.Add(-time.Minute),
		lastUsed:  now,

		completedRequests: 3,
		reusedRequests:    2,

		modelBufferBytes: 4 * 1024 * 1024 * 1024,
		kvBufferBytes:    56 * 1024 * 1024,
	}

	publishInferenceEngineState(
		engine,
		protocol.InferenceEngineIdle,
	)

	snapshots := snapshotInferenceEngines()

	if len(snapshots) != 1 {
		t.Fatal("Missing engine telemetry")
	}

	snapshot := snapshots[0]

	if snapshot.State != protocol.InferenceEngineIdle ||
		snapshot.CompletedRequests != 3 ||
		snapshot.ReusedRequests != 2 ||
		snapshot.ContextTokens != 1024 {

		t.Fatal("Incorrect engine telemetry")
	}

	// Mutating an engine must not mutate an existing snapshot.
	engine.completedRequests = 4

	if snapshotInferenceEngines()[0].CompletedRequests != 3 {
		t.Fatal("Published snapshot was mutated")
	}

	// Consumers must not be able to mutate the stored snapshot.
	*snapshots[0].LastUsedAt = time.Time{}

	if snapshotInferenceEngines()[0].LastUsedAt.IsZero() {
		t.Fatal("Snapshot timestamp was mutated")
	}

	publishInferenceEngineState(
		engine,
		protocol.InferenceEngineBusy,
	)

	if snapshotInferenceEngines()[0].State !=
		protocol.InferenceEngineBusy {

		t.Fatal("State transition not published")
	}

	publishInferenceEngineState(nil, "")

	if len(snapshotInferenceEngines()) != 0 {
		t.Fatal("Released engine remains advertised")
	}
}

func TestInferenceTelemetryDoesNotBlock(t *testing.T) {
	manager := &residentInference

	manager.mu.Lock()
	defer manager.mu.Unlock()

	done := make(chan struct{})

	go func() {
		_ = snapshotInferenceEngines()
		close(done)
	}()

	select {
	case <-done:
		// Telemetry remains available while executing.
	case <-time.After(time.Second):
		t.Fatal("Heartbeat telemetry blocked by engine mutex")
	}
}
