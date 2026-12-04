package main

import (
	"ai-cluster/protocol"
	"testing"
	"time"
)

func TestResidentVulkanIdentity(t *testing.T) {

	const uuid = "GPU-11111111-2222-3333-4444-555555555555"
	const driver = "1234567890abcdef1234567890abcdef"
	const gib = uint64(1024 * 1024 * 1024)

	gpu := inferenceGPUSelection{
		Backend:             "Vulkan",
		UUID:                uuid,
		PCIBusID:            "0000:01:00.0",
		DriverAPI:           int(protocol.VulkanAPIVersion12),
		VulkanDriverUUID:    driver,
		VulkanDriverVersion: 123456,
		TotalBytes:          8 * gib,
	}

	fixture := func() protocol.VulkanTelemetry {

		return protocol.VulkanTelemetry{
			Initialized:        true,
			InstanceAPIVersion: protocol.VulkanAPIVersion12,
			MeasuredAt:         time.Now().UTC(),

			Devices: []protocol.VulkanDevice{
				{
					Index:                    0,
					UUID:                     uuid,
					Name:                     "Test discrete GPU",
					PCIBusID:                 "0000:01:00.0",
					DriverUUID:               driver,
					DriverVersion:            123456,
					APIVersion:               protocol.VulkanAPIVersion12,
					DeviceType:               protocol.VulkanDeviceDiscrete,
					ComputeQueue:             true,
					StorageBuffer16BitAccess: true,
					DeviceLocalBytes:         8 * gib,
					MemoryBudgetSupported:    true,
					MemoryBudgetBytes:        7 * gib,
					MemoryUsageBytes:         5 * gib,
					AvailableBudgetBytes:     2 * gib,
				},
			},
		}
	}

	valid := fixture()

	if !validResidentVulkanIdentity(&gpu, &valid) {
		t.Fatal("Valid resident Vulkan GPU rejected")
	}

	pressure, measured := inferenceVulkanMemoryPressure(
		&gpu, &valid,
	)

	if !measured || pressure {
		t.Fatal("Healthy Vulkan memory rejected")
	}

	cases := map[string]func(*protocol.VulkanTelemetry){

		"Different PCI": func(v *protocol.VulkanTelemetry) {
			v.Devices[0].PCIBusID = "0000:02:00.0"
		},

		"Different driver UUID": func(v *protocol.VulkanTelemetry) {
			v.Devices[0].DriverUUID =
				"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		},

		"Different driver version": func(v *protocol.VulkanTelemetry) {
			v.Devices[0].DriverVersion++
		},

		"Different API version": func(v *protocol.VulkanTelemetry) {
			v.Devices[0].APIVersion++
		},

		"Different memory capacity": func(v *protocol.VulkanTelemetry) {
			v.Devices[0].DeviceLocalBytes = 16 * gib
		},

		"Missing GPU": func(v *protocol.VulkanTelemetry) {
			v.Devices = nil
		},

		"Ambiguous GPU": func(v *protocol.VulkanTelemetry) {
			duplicate := v.Devices[0]
			duplicate.Index = 1
			v.Devices = append(v.Devices, duplicate)
		},

		"Expired telemetry": func(v *protocol.VulkanTelemetry) {
			v.MeasuredAt = time.Now().Add(-time.Hour)
		},

		"Missing memory budget": func(v *protocol.VulkanTelemetry) {
			v.Devices[0].MemoryBudgetSupported = false
		},

		"Vulkan unavailable": func(v *protocol.VulkanTelemetry) {
			v.Initialized = false
		},
	}

	for name, modify := range cases {

		t.Run(name, func(t *testing.T) {

			candidate := fixture()
			modify(&candidate)

			if validResidentVulkanIdentity(&gpu, &candidate) {
				t.Fatal("Invalid resident Vulkan GPU accepted")
			}
		})
	}

	t.Run("Memory pressure", func(t *testing.T) {

		candidate := fixture()

		candidate.Devices[0].MemoryUsageBytes = 7 * gib
		candidate.Devices[0].AvailableBudgetBytes = 0

		pressure, measured := inferenceVulkanMemoryPressure(
			&gpu, &candidate,
		)

		if !measured || !pressure {
			t.Fatal("Vulkan memory exhaustion ignored")
		}
	})
}
