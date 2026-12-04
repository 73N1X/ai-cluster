package main

import (
	"ai-cluster/protocol"
	"testing"
)

func TestLegacyWorkerRejectsVulkanBenchmark(t *testing.T) {

	request, ok := protocol.PerformanceVulkanBenchmarkRequest(
		protocol.PerformanceBasicV1,
		"gpu-11111111-1111-1111-1111-111111111111",
		"llama-b12674-vulkan-win-amd64",
		protocol.VulkanAPIVersion12,
		"7bae5eb392a1529290f25ac28b6be181",
		123456,
	)

	if !ok {
		t.Fatal("Benchmark construction failed")
	}

	node := &protocol.Node{
		Capabilities: &protocol.WorkerCapabilities{
			InferenceExecution:    true,
			MultiBackendInference: true,
			NativeVulkanProbe:     true,
			MultiRuntimeRegistry:  true,
			GPUSelection:          true,
		},
		Compute: &protocol.ComputeTelemetry{},
	}

	if benchmarkDeviceIdentityCompatible(node, request) {
		t.Fatal("Legacy Worker accepted Vulkan benchmark")
	}
}

func TestLegacyCUDABenchmarkCompatibility(t *testing.T) {

	const runtime = "llama-b12674-cuda12.4-win-amd64"

	request, ok := protocol.PerformanceBenchmarkRequest(
		protocol.PerformanceBasicV1,
		"gpu-11111111-1111-1111-1111-111111111111",
		runtime,
		13040,
	)

	if !ok {
		t.Fatal("CUDA benchmark construction failed")
	}

	node := &protocol.Node{
		Capabilities: &protocol.WorkerCapabilities{
			InferenceExecution: true,
			GPUSelection:       true,
		},
		Compute: &protocol.ComputeTelemetry{
			CUDAInitialized: true,
			RuntimeID:       runtime,
			CUDADriverAPI:   13040,
		},
	}

	if !benchmarkDeviceIdentityCompatible(node, request) {
		t.Fatal("Legacy CUDA compatibility broken")
	}

	node.Compute.CUDADriverAPI++

	if benchmarkDeviceIdentityCompatible(node, request) {
		t.Fatal("Changed CUDA driver accepted")
	}
}
