package main

import (
	"ai-cluster/protocol"
	"os"
	"strings"
	"time"
)

func automaticModelID() string {
	return os.Getenv("CLUSTER_AUTO_MODEL")
}

func automaticModelIDs() []string {
	raw := os.Getenv("CLUSTER_AUTO_MODELS")

	if strings.TrimSpace(raw) == "" {
		raw = automaticModelID()
	}

	ids := make([]string, 0)
	seen := make(map[string]bool)

	for _, value := range strings.Split(raw, ",") {
		id := strings.TrimSpace(value)

		if id == "" || seen[id] {
			continue
		}

		seen[id] = true
		ids = append(ids, id)
	}

	return ids
}

func modelNodeReady(
	node *protocol.Node,
) bool {

	if node != nil &&
		node.Compute != nil &&
		(node.Compute.RuntimeRecoveryPending ||
			node.Compute.ModelRecoveryPending) {

		return false
	}

	if node == nil ||
		time.Since(node.LastSeen) > NodeTimeout ||
		node.Capabilities == nil ||
		!node.Capabilities.ModelProvision ||
		node.Network == nil ||
		!node.Network.Connected ||
		!validNetworkAddress(node.Network.Address) ||
		node.Compute == nil {
		return false
	}

	normalizeRuntimeTelemetry(node)

	return node.Compute.RuntimeReady
}

func modelJobCompatible(
	node *protocol.Node,
	modelID string,
	sequence uint64,
) bool {
	if masterModelCatalog == nil ||
		masterModelCatalog.Sequence != sequence ||
		!modelNodeReady(node) {
		return false
	}

	model := masterModelDistribution(modelID)

	if model == nil {
		return false
	}

	compute := node.Compute

	if compute.DiskTotalBytes == 0 ||
		compute.DiskFreeBytes >
			compute.DiskTotalBytes ||
		compute.DiskFreeBytes <
			uint64(model.RequiredDiskBytes) {
		return false
	}

	runtime := masterRuntimeDistribution(
		compute.RuntimeID,
	)

	if runtime == nil {
		return false
	}

	if runtime.Backend == "Vulkan" {

		if !node.Capabilities.NativeVulkanProbe ||
			!node.Capabilities.MultiRuntimeRegistry ||
			compute.Vulkan == nil ||
			!compute.Vulkan.Initialized {

			return false
		}

		for _, device := range compute.Vulkan.Devices {

			if !device.HardwareCandidate() ||
				!validVulkanDeviceTelemetry(&device) ||
				device.APIVersion < runtime.MinVulkanAPIVersion {

				continue
			}

			if device.DeviceLocalBytes >= uint64(model.DownloadBytes) {
				return true
			}
		}

		return false
	}

	if runtime.Backend != "CUDA" {
		return false
	}

	// Initial conservative provisioning policy.
	// Model weights should fit within one compatible GPU.
	// Actual inference readiness requires a real load test.
	for _, device := range compute.CUDADevices {

		if device.ComputeMajor <
			runtime.MinComputeMajor {
			continue
		}

		if device.ComputeMajor >= 12 &&
			runtime.CUDAToolkit < 12080 {
			continue
		}

		if device.MemoryBytes >=
			uint64(model.DownloadBytes) {
			return true
		}
	}

	return false
}

func automaticModelAllowed(
	workerID string,
	modelID string,
) bool {

	targetedModel := strings.TrimSpace(
		os.Getenv("CLUSTER_TARGETED_MODEL"),
	)

	if targetedModel == "" || modelID != targetedModel {
		return true
	}

	for _, id := range strings.Split(
		os.Getenv("CLUSTER_TARGETED_MODEL_WORKERS"), ",",
	) {
		if strings.TrimSpace(id) == workerID &&
			workerID != "" {
			return true
		}
	}

	return false
}
