package main

import (
	"ai-cluster/protocol"
	"context"
	"sync"
	"testing"
)

func TestGPUManagerRegistryIdentity(t *testing.T) {

	registry := newInferenceGPUManagerRegistry(
		context.Background(),
	)

	defer registry.Close()

	first, err := registry.Manager(
		"pci/0000:01:00.0",
	)

	if err != nil {
		t.Fatal(err)
	}

	same, err := registry.Manager(
		"pci/0000:01:00.0",
	)

	if err != nil || same != first {
		t.Fatal("Physical GPU manager duplicated", err)
	}

	second, err := registry.Manager(
		"pci/0000:02:00.0",
	)

	if err != nil || second == first {
		t.Fatal("Independent GPU manager unavailable", err)
	}

	if len(registry.Snapshot()) != 2 {
		t.Fatal("Incorrect GPU manager inventory")
	}

	if _, err := registry.Manager(
		"uuid-only",
	); err == nil {
		t.Fatal("Unverified resource identity accepted")
	}
}

func TestGPUManagerRegistryConcurrentAccess(t *testing.T) {

	registry := newInferenceGPUManagerRegistry(
		context.Background(),
	)

	defer registry.Close()

	const count = 64

	var wg sync.WaitGroup

	results := make(
		chan *inferenceEngineManager, count,
	)

	for i := 0; i < count; i++ {

		wg.Add(1)

		go func() {

			defer wg.Done()

			manager, err := registry.Manager(
				"pci/0000:01:00.0",
			)

			if err != nil {
				t.Error(err)
				return
			}

			results <- manager
		}()
	}

	wg.Wait()
	close(results)

	var expected *inferenceEngineManager

	for manager := range results {

		if expected == nil {
			expected = manager
		}

		if expected != manager {
			t.Fatal("Concurrent resource duplication")
		}
	}

	if len(registry.Snapshot()) != 1 {
		t.Fatal("Duplicate physical resource registered")
	}
}

func TestGPUManagerRegistryLifecycle(t *testing.T) {

	registry := newInferenceGPUManagerRegistry(
		context.Background(),
	)

	first, err := registry.Manager(
		"pci/0000:01:00.0",
	)

	if err != nil {
		t.Fatal(err)
	}

	if err := registry.Drain(); err != nil {
		t.Fatal(err)
	}

	same, err := registry.Manager(
		"pci/0000:01:00.0",
	)

	if err != nil || same != first {
		t.Fatal("Drain invalidated GPU registry", err)
	}

	if err := registry.Close(); err != nil {
		t.Fatal(err)
	}

	if _, err := registry.Manager(
		"pci/0000:02:00.0",
	); err == nil {
		t.Fatal("Closed registry accepted new resources")
	}
}

func TestGPUManagerPhysicalReservation(t *testing.T) {

	manager := &inferenceEngineManager{
		resourceID: "pci/0000:01:00.0",
	}

	gpu := &inferenceGPUSelection{
		PCIBusID: "0000:01:00.0",
		Backend:  "CUDA",
	}

	if err := manager.verifyGPUResource(gpu); err != nil {
		t.Fatal(err)
	}

	gpu.Backend = "Vulkan"

	if err := manager.verifyGPUResource(gpu); err != nil {
		t.Fatal("Backend changed physical resource identity")
	}

	gpu.PCIBusID = "0000:02:00.0"

	if err := manager.verifyGPUResource(gpu); err == nil {
		t.Fatal("Wrong GPU resource accepted")
	}

	gpu.PCIBusID = ""

	if err := manager.verifyGPUResource(gpu); err == nil {
		t.Fatal("Missing physical identity accepted")
	}

	if err := manager.verifyGPUResource(nil); err == nil {
		t.Fatal("Missing device accepted")
	}
}

func TestGPUManagerTelemetryIsolation(t *testing.T) {

	first := &inferenceEngineManager{
		resourceID: "pci/0000:01:00.0",
	}

	second := &inferenceEngineManager{
		resourceID: "pci/0000:02:00.0",
	}

	defer first.publishState(nil, "")
	defer second.publishState(nil, "")

	first.publishState(
		&persistentInferenceEngine{
			key: inferenceEngineKey{
				GPUUUID: "gpu-first",
			},
		},
		protocol.InferenceEngineIdle,
	)

	second.publishState(
		&persistentInferenceEngine{
			key: inferenceEngineKey{
				GPUUUID: "gpu-second",
			},
		},
		protocol.InferenceEngineIdle,
	)

	first.publishState(nil, "")

	found := false

	for _, snapshot := range snapshotInferenceEngines() {

		if snapshot.GPUUUID == "gpu-first" {
			t.Fatal("Released engine telemetry retained")
		}

		if snapshot.GPUUUID == "gpu-second" {
			found = true
		}
	}

	if !found {
		t.Fatal("Independent engine telemetry removed")
	}
}
