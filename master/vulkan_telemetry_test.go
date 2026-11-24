package main

import (
	"ai-cluster/protocol"
	"testing"
	"time"
)

func validTestVulkan() *protocol.VulkanTelemetry {
	const gib = uint64(1024 * 1024 * 1024)

	return &protocol.VulkanTelemetry{
		Initialized:        true,
		InstanceAPIVersion: protocol.VulkanAPIVersion12,
		MeasuredAt:         time.Now().UTC(),

		Devices: []protocol.VulkanDevice{
			{
				Index:      0,
				UUID:       "GPU-11111111-2222-3333-4444-555555555555",
				DriverUUID: "1234567890abcdef1234567890abcdef",

				Name:     "Test Vulkan GPU",
				VendorID: 0x1002,
				DeviceID: 0x731f,

				DeviceType: protocol.VulkanDeviceDiscrete,

				APIVersion: protocol.VulkanAPIVersion12,

				ComputeQueue: true,

				DeviceLocalBytes: 8 * gib,

				MemoryBudgetSupported: true,

				MemoryBudgetBytes:    7 * gib,
				MemoryUsageBytes:     2 * gib,
				AvailableBudgetBytes: 5 * gib,
			},
		},
	}
}

func TestVulkanIndependentFromCUDA(t *testing.T) {
	node := protocol.Node{
		Compute: &protocol.ComputeTelemetry{
			MeasuredAt:      time.Now().UTC(),
			CUDAInitialized: false,
			Vulkan:          validTestVulkan(),
		},
	}

	if err := validateComputeTelemetry(&node); err != nil {
		t.Fatal(err)
	}

	if node.Compute.Vulkan == nil ||
		!node.Compute.Vulkan.Initialized ||
		len(node.Compute.Vulkan.Devices) != 1 {

		t.Fatal("Vulkan rejected because CUDA is unavailable")
	}

	if node.Compute.RuntimeReady {
		t.Fatal("Hardware discovery incorrectly enabled runtime")
	}
}

func TestNormalizeVulkanTelemetry(t *testing.T) {

	cases := []struct {
		name     string
		modify   func(*protocol.VulkanTelemetry)
		accepted bool
	}{
		{
			"Valid",
			func(v *protocol.VulkanTelemetry) {},
			true,
		},
		{
			"Invalid UUID",
			func(v *protocol.VulkanTelemetry) {
				v.Devices[0].UUID = "invalid"
			},
			false,
		},
		{
			"Invalid memory",
			func(v *protocol.VulkanTelemetry) {
				v.Devices[0].DeviceLocalBytes = 100
			},
			false,
		},
		{
			"Invalid index",
			func(v *protocol.VulkanTelemetry) {
				v.Devices[0].Index = 32
			},
			false,
		},
		{
			"Expired",
			func(v *protocol.VulkanTelemetry) {
				v.MeasuredAt = time.Now().Add(-time.Hour)
			},
			false,
		},
		{
			"Unsupported budget",
			func(v *protocol.VulkanTelemetry) {
				v.Devices[0].MemoryBudgetSupported = false
			},
			false,
		},
		{
			"Invalid PCI",
			func(v *protocol.VulkanTelemetry) {
				v.Devices[0].PCIBusID = "invalid"
			},
			false,
		},
		{
			"Unknown device type",
			func(v *protocol.VulkanTelemetry) {
				v.Devices[0].DeviceType = 100
			},
			false,
		},
	}

	for _, tc := range cases {

		t.Run(tc.name, func(t *testing.T) {

			v := validTestVulkan()

			tc.modify(v)

			node := protocol.Node{
				Compute: &protocol.ComputeTelemetry{
					MeasuredAt: time.Now().UTC(),
					Vulkan:     v,
				},
			}

			if err := validateComputeTelemetry(&node); err != nil {
				t.Fatal("Heartbeat rejected:", err)
			}

			accepted := node.Compute.Vulkan != nil &&
				node.Compute.Vulkan.Initialized &&
				len(node.Compute.Vulkan.Devices) > 0

			if accepted != tc.accepted {
				t.Fatalf(
					"Accepted=%t expected=%t",
					accepted, tc.accepted,
				)
			}
		})
	}
}

func TestVulkanPreservesNativeIndexes(t *testing.T) {

	telemetry := validTestVulkan()

	duplicate := telemetry.Devices[0]

	duplicate.Index = 3

	telemetry.Devices = append(
		telemetry.Devices, duplicate,
	)

	node := protocol.Node{
		Compute: &protocol.ComputeTelemetry{
			MeasuredAt: time.Now().UTC(),
			Vulkan:     telemetry,
		},
	}

	normalizeVulkanTelemetry(&node)

	if len(node.Compute.Vulkan.Devices) != 2 ||
		node.Compute.Vulkan.Devices[1].Index != 3 {

		t.Fatal("Original Vulkan enumeration was lost")
	}
}
