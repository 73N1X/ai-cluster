package main

import (
	"ai-cluster/protocol"
	"testing"
)

func TestVulkanLUIDRuntimeCompatibility(t *testing.T) {

	node := &protocol.Node{
		OS:      "windows",
		Version: "0.8.6-dev",
		Compute: &protocol.ComputeTelemetry{},
	}

	device := protocol.VulkanDevice{
		UUID:      "GPU-00000000-0300-0000-0000-000000000000",
		LUID:      "5408010000000000",
		LUIDValid: true,
		NodeMask:  1,
	}

	runtime := &protocol.RuntimeDistribution{
		ID:      "llama-b12674-ac2-vulkan-win-amd64",
		Backend: "Vulkan",
	}

	if !vulkanExecutionRuntimeCompatible(
		node, runtime, device,
	) {
		t.Fatal("Updated Worker with ac2 rejected")
	}

	node.Version = "0.8.5-dev"

	if vulkanExecutionRuntimeCompatible(
		node, runtime, device,
	) {
		t.Fatal("Legacy Worker accepted for LUID")
	}

	node.Version = "0.8.6-dev"

	runtime.ID = "llama-b12674-ac1-vulkan-win-amd64"

	if vulkanExecutionRuntimeCompatible(
		node, runtime, device,
	) {
		t.Fatal("PCI-only runtime accepted for LUID")
	}

	device.PCIBusID = "0000:03:00.0"

	if !vulkanExecutionRuntimeCompatible(
		node, runtime, device,
	) {
		t.Fatal("Existing PCI path rejected")
	}
}
