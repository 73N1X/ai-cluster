package main

import (
	"ai-cluster/ipc"
	"ai-cluster/protocol"
	"testing"
	"time"
)

func TestDesktopNativeAMDInventory(t *testing.T) {

	now := time.Now().UTC()

	const uuid = "GPU-00000000-0300-0000-0000-000000000000"
	const luid = "9d3c010000000000"

	legacy := []protocol.GPU{
		{
			Name:        "AMD Radeon RX 5700 XT",
			Vendor:      "AMD",
			Backend:     "Vulkan",
			VRAMTotalMB: 8176,
			VRAMFreeMB:  7382,
		},
	}

	native := &protocol.VulkanTelemetry{
		Initialized: true,
		MeasuredAt:  now,
		Devices: []protocol.VulkanDevice{
			{
				Name:       "AMD Radeon RX 5700 XT",
				UUID:       uuid,
				LUID:       luid,
				LUIDValid:  true,
				NodeMask:   1,
				VendorID:   0x1002,
				DeviceType: protocol.VulkanDeviceDiscrete,

				DeviceLocalBytes:      8573157376,
				MemoryBudgetSupported: true,
				MemoryBudgetBytes:     7741161472,
				AvailableBudgetBytes:  7741161472,
			},
		},
	}

	compute := &protocol.ComputeTelemetry{
		Vulkan: native,
	}

	result := desktopHardwareSnapshot(legacy, compute)

	if len(result.GPUs) != 1 ||
		result.GPUs[0].UUID != uuid {

		t.Fatalf("Native UUID missing: %+v", result.GPUs)
	}

	if legacy[0].UUID != "" ||
		legacy[0].VRAMFreeMB != 7382 {

		t.Fatal("Scheduler inventory modified")
	}

	hardware := &hardwareCache{
		vulkan: native,
	}

	hardware.live.gpus = []ipc.GPUSensors{
		{
			Source:      "ADLX",
			AdapterLUID: luid,
			MeasuredAt:  now.Format(time.RFC3339Nano),

			TemperatureC:   sensorPtr(float64(50)),
			HotspotC:       sensorPtr(float64(51)),
			UtilizationPct: sensorPtr(float64(4)),
			MemoryUsedMB:   sensorPtr(uint64(2883)),
		},
	}

	hardware.attachLiveTelemetry(result)

	sensors := result.GPUs[0].Sensors

	if sensors == nil ||
		sensors.Source != "ADLX" ||
		sensors.UUID != uuid ||
		sensors.TemperatureC == nil ||
		*sensors.TemperatureC != 50 {

		t.Fatalf("ADLX integration failed: %+v", sensors)
	}

	t.Log("[OK] Exact RX 5700 XT IPC failure reproduced and corrected")
}

func TestDesktopNativeAMDInventoryRejectsAmbiguity(t *testing.T) {

	now := time.Now().UTC()

	const mib = 1048576

	legacy := []protocol.GPU{
		{
			Name:        "Identical AMD GPU",
			Vendor:      "AMD",
			Backend:     "Vulkan",
			VRAMTotalMB: 8192,
			VRAMFreeMB:  7000,
		},
		{
			Name:        "Identical AMD GPU",
			Vendor:      "AMD",
			Backend:     "Vulkan",
			VRAMTotalMB: 8192,
			VRAMFreeMB:  6000,
		},
	}

	first := protocol.VulkanDevice{
		Name:                  "Identical AMD GPU",
		UUID:                  "GPU-00000001-0000-0000-0000-000000000001",
		VendorID:              0x1002,
		DeviceType:            protocol.VulkanDeviceDiscrete,
		DeviceLocalBytes:      8192 * mib,
		MemoryBudgetSupported: true,
		MemoryBudgetBytes:     7500 * mib,
		AvailableBudgetBytes:  7000 * mib,
	}

	second := first
	second.UUID = "GPU-00000002-0000-0000-0000-000000000002"
	second.AvailableBudgetBytes = 6000 * mib

	native := &protocol.VulkanTelemetry{
		Initialized: true,
		MeasuredAt:  now,
		Devices:     []protocol.VulkanDevice{first, second},
	}

	compute := &protocol.ComputeTelemetry{
		Vulkan: native,
	}

	result := desktopGPUInventory(legacy, compute, now)

	if len(result) != 2 ||
		result[0].UUID != first.UUID ||
		result[1].UUID != second.UUID {

		t.Fatal("Distinct native identities lost")
	}

	native.Devices[1].UUID = first.UUID

	result = desktopGPUInventory(legacy, compute, now)

	if result[0].UUID != "" || result[1].UUID != "" {
		t.Fatal("Duplicate UUID accepted")
	}

	native.Devices = []protocol.VulkanDevice{first}

	result = desktopGPUInventory(legacy, compute, now)

	if len(result) != 2 || result[0].UUID != "" {
		t.Fatal("Partial native inventory accepted")
	}

	native.Devices = []protocol.VulkanDevice{first, second}
	native.MeasuredAt = now.Add(-11 * time.Minute)

	result = desktopGPUInventory(legacy, compute, now)

	if result[0].UUID != "" {
		t.Fatal("Expired native inventory accepted")
	}
}
