package main

import (
	"ai-cluster/protocol"
	"testing"
)

func TestWorkerRuntimeCatalogCompatibility(t *testing.T) {

	cuda := protocol.RuntimeDistribution{
		Backend: "CUDA",
	}

	vulkan := protocol.RuntimeDistribution{
		Backend: "Vulkan",
	}

	legacy := &protocol.Node{
		Capabilities: &protocol.WorkerCapabilities{
			RuntimeProvision: true,
		},
	}

	modern := &protocol.Node{
		Capabilities: &protocol.WorkerCapabilities{
			RuntimeProvision:     true,
			MultiRuntimeRegistry: true,
			NativeVulkanProbe:    true,
		},
	}

	cudaCatalog := &protocol.RuntimeCatalog{
		Sequence: 2,
		Runtimes: []protocol.RuntimeDistribution{
			cuda,
		},
	}

	mixedCatalog := &protocol.RuntimeCatalog{
		Sequence: 3,
		Runtimes: []protocol.RuntimeDistribution{
			cuda,
			vulkan,
		},
	}

	if !workerSupportsRuntimeCatalog(
		legacy, cudaCatalog,
	) {
		t.Fatal("Legacy CUDA catalog rejected")
	}

	if workerSupportsRuntimeCatalog(
		legacy, mixedCatalog,
	) {
		t.Fatal("Legacy Worker accepted mixed catalog")
	}

	if !workerSupportsRuntimeCatalog(
		modern, mixedCatalog,
	) {
		t.Fatal("Modern Worker rejected mixed catalog")
	}

	if workerSupportsRuntimeBackend(
		legacy, &vulkan,
	) {
		t.Fatal("Legacy Worker accepted Vulkan runtime")
	}

	if !workerSupportsRuntimeBackend(
		modern, &vulkan,
	) {
		t.Fatal("Modern Worker rejected Vulkan runtime")
	}

	if !workerSupportsRuntimeBackend(
		modern, &cuda,
	) {
		t.Fatal("Modern Worker rejected CUDA runtime")
	}
}
