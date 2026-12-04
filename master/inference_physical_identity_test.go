package main

import (
	"ai-cluster/protocol"
	"testing"
)

func TestInferencePhysicalIdentityAcrossBackends(t *testing.T) {

	cuda := protocol.CUDADevice{
		UUID:      "GPU-11111111-1111-1111-1111-111111111111",
		PCIBusID:  "0000:01:00.0",
		LUID:      "0102030405060708",
		LUIDValid: true,
		NodeMask:  1,
	}

	vulkan := protocol.VulkanDevice{
		UUID:      "GPU-22222222-2222-2222-2222-222222222222",
		PCIBusID:  cuda.PCIBusID,
		LUID:      cuda.LUID,
		LUIDValid: true,
		NodeMask:  1,
	}

	node := &protocol.Node{
		ID: "worker-a",
		Compute: &protocol.ComputeTelemetry{
			CUDADevices: []protocol.CUDADevice{cuda},
		},
	}

	cudaKey := inferencePhysicalKey(
		node.ID,
		"CUDA",
		cuda.PhysicalIdentity(),
	)

	vulkanKey, valid := inferenceVulkanPhysicalKey(
		node, vulkan,
	)

	if !valid || cudaKey != vulkanKey {
		t.Fatal("Same physical GPU was not reconciled")
	}

	// Contradictory PCI and LUID identity.
	vulkan.PCIBusID = "0000:02:00.0"

	if _, valid := inferenceVulkanPhysicalKey(
		node, vulkan,
	); valid {
		t.Fatal("Conflicting physical identity accepted")
	}

	// Same UUID but different physical hardware.
	vulkan.UUID = cuda.UUID
	vulkan.LUID = "1112131415161718"

	if _, valid := inferenceVulkanPhysicalKey(
		node, vulkan,
	); valid {
		t.Fatal("Contradictory GPU UUID accepted")
	}
}

func TestInferencePhysicalIdentityWorkerScope(t *testing.T) {

	identity := protocol.PhysicalGPUIdentity{
		PCIBusID: "0000:01:00.0",
	}

	first := inferencePhysicalKey(
		"worker-a", "CUDA", identity,
	)

	second := inferencePhysicalKey(
		"worker-b", "CUDA", identity,
	)

	if first == second {
		t.Fatal("Physical identity escaped Worker scope")
	}
}

func TestInferencePhysicalIdentityWithoutPCI(t *testing.T) {

	identity := protocol.PhysicalGPUIdentity{
		UUID: "GPU-11111111-1111-1111-1111-111111111111",
	}

	cuda := inferencePhysicalKey(
		"worker-a", "CUDA", identity,
	)

	vulkan := inferencePhysicalKey(
		"worker-a", "Vulkan", identity,
	)

	if cuda == vulkan {
		t.Fatal("Unverified identities were merged")
	}
}

func TestInferenceAutomaticFeatureFlag(t *testing.T) {

	t.Setenv("CLUSTER_INFERENCE_JOBS", "1")
	t.Setenv("CLUSTER_AUTO_INFERENCE", "0")

	if automaticInferenceEnabled() {
		t.Fatal("Disabled automatic scheduler enabled")
	}

	t.Setenv("CLUSTER_AUTO_INFERENCE", "1")

	if !automaticInferenceEnabled() {
		t.Fatal("Automatic scheduler did not enable")
	}

	t.Setenv("CLUSTER_INFERENCE_JOBS", "0")

	if automaticInferenceEnabled() {
		t.Fatal("Automatic scheduler bypassed global policy")
	}
}
