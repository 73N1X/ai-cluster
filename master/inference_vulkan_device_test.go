package main

import (
	"ai-cluster/protocol"
	"testing"
	"time"
)

func TestVulkanBackendAuthorization(t *testing.T) {

	previous := masterRuntimeCatalog

	t.Cleanup(func() {
		masterRuntimeCatalog = previous
	})

	const runtimeID = "llama-b12674-vulkan-win-amd64"
	const uuid = "GPU-11111111-2222-3333-4444-555555555555"
	const gib = uint64(1024 * 1024 * 1024)

	masterRuntimeCatalog = &protocol.RuntimeCatalog{
		Sequence: 3,
		Runtimes: []protocol.RuntimeDistribution{
			{
				ID:                  runtimeID,
				Backend:             "Vulkan",
				Version:             "b12674",
				OS:                  "windows",
				Arch:                "amd64",
				MinVulkanAPIVersion: protocol.VulkanAPIVersion12,
			},
		},
	}

	fixture := func() *protocol.Node {

		now := time.Now().UTC()

		return &protocol.Node{
			OS:       "windows",
			Arch:     "amd64",
			LastSeen: now,

			Capabilities: &protocol.WorkerCapabilities{
				RuntimeProvision:      true,
				ModelProvision:        true,
				InferenceExecution:    true,
				GPUSelection:          true,
				NativeVulkanProbe:     true,
				MultiRuntimeRegistry:  true,
				MultiBackendInference: true,
			},

			Network: &protocol.NetworkTelemetry{
				Connected: true,
				Address:   "100.64.0.10",
			},

			Compute: &protocol.ComputeTelemetry{

				CUDAInitialized: false,
				MeasuredAt:      now,

				DiskFreeBytes:  100 * gib,
				DiskTotalBytes: 200 * gib,

				RuntimeReady:      true,
				RuntimeID:         runtimeID,
				RuntimeVersion:    "b12674",
				RuntimeMeasuredAt: &now,

				Runtimes: []protocol.InstalledRuntimeTelemetry{
					{
						ID:         runtimeID,
						Backend:    "Vulkan",
						Version:    "b12674",
						Ready:      true,
						MeasuredAt: now,
					},
				},

				Vulkan: &protocol.VulkanTelemetry{
					Initialized:        true,
					InstanceAPIVersion: protocol.VulkanAPIVersion12,
					MeasuredAt:         now,

					Devices: []protocol.VulkanDevice{
						{
							Index:                    0,
							UUID:                     uuid,
							Name:                     "Discrete Vulkan GPU",
							DriverUUID:               "1234567890abcdef1234567890abcdef",
							PCIBusID:                 "0000:01:00.0",
							DeviceType:               protocol.VulkanDeviceDiscrete,
							APIVersion:               protocol.VulkanAPIVersion12,
							ComputeQueue:             true,
							StorageBuffer16BitAccess: true,
							DeviceLocalBytes:         8 * gib,
							MemoryBudgetSupported:    true,
							MemoryBudgetBytes:        7 * gib,
							MemoryUsageBytes:         1 * gib,
							AvailableBudgetBytes:     6 * gib,
						},
					},
				},
			},
		}
	}

	request := &protocol.InferenceRequest{
		Backend:   "Vulkan",
		RuntimeID: runtimeID,
		GPUUUID:   uuid,
	}

	if !vulkanInferenceDeviceCompatible(
		fixture(), request,
	) {
		t.Fatal("Vulkan-only Worker rejected")
	}

	if !modelNodeReady(fixture()) {
		t.Fatal("Vulkan-only model readiness rejected")
	}

	cases := map[string]func(*protocol.Node){

		"Legacy Worker": func(n *protocol.Node) {
			n.Capabilities.MultiBackendInference = false
		},

		"Runtime not ready": func(n *protocol.Node) {
			n.Compute.Runtimes[0].Ready = false
		},

		"Missing runtime inventory": func(n *protocol.Node) {
			n.Compute.Runtimes = nil
		},

		"Expired runtime health": func(n *protocol.Node) {
			n.Compute.Runtimes[0].MeasuredAt =
				time.Now().Add(-time.Hour)
		},

		"Expired Vulkan telemetry": func(n *protocol.Node) {
			n.Compute.Vulkan.MeasuredAt =
				time.Now().Add(-time.Hour)
		},

		"Missing PCI": func(n *protocol.Node) {
			n.Compute.Vulkan.Devices[0].PCIBusID = ""
		},

		"Integrated GPU": func(n *protocol.Node) {
			n.Compute.Vulkan.Devices[0].DeviceType =
				protocol.VulkanDeviceIntegrated
		},

		"Missing memory budget": func(n *protocol.Node) {
			d := &n.Compute.Vulkan.Devices[0]
			d.MemoryBudgetSupported = false
			d.MemoryBudgetBytes = 0
			d.MemoryUsageBytes = 0
			d.AvailableBudgetBytes = 0
		},

		"Ambiguous UUID": func(n *protocol.Node) {
			duplicate := n.Compute.Vulkan.Devices[0]
			duplicate.Index = 1
			duplicate.PCIBusID = "0000:02:00.0"

			n.Compute.Vulkan.Devices = append(
				n.Compute.Vulkan.Devices,
				duplicate,
			)
		},
	}

	for name, modify := range cases {

		t.Run(name, func(t *testing.T) {

			node := fixture()

			modify(node)

			if vulkanInferenceDeviceCompatible(
				node, request,
			) {
				t.Fatal("Incompatible Vulkan Worker accepted")
			}
		})
	}

	t.Run("Vulkan model provisioning", func(t *testing.T) {

		setupModelTestCatalog(t)

		node := fixture()

		model := masterModelCatalog.Models[0]

		if !modelJobCompatible(
			node,
			model.ID,
			masterModelCatalog.Sequence,
		) {
			t.Fatal("Vulkan-only model provisioning rejected")
		}

		node.Compute.Vulkan.Devices[0].DeviceLocalBytes = 1024
		node.Compute.Vulkan.Devices[0].MemoryBudgetBytes = 1024
		node.Compute.Vulkan.Devices[0].MemoryUsageBytes = 0
		node.Compute.Vulkan.Devices[0].AvailableBudgetBytes = 1024

		if modelJobCompatible(
			node,
			model.ID,
			masterModelCatalog.Sequence,
		) {
			t.Fatal("Insufficient Vulkan capacity accepted")
		}
	})
}
