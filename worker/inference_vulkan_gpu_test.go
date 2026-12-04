package main

import (
	"ai-cluster/protocol"
	"testing"
	"time"
)

func testVulkanInferenceResources() *inferenceResources {

	return &inferenceResources{

		Runtime: &protocol.RuntimeDistribution{
			Backend:             "Vulkan",
			MinVulkanAPIVersion: protocol.VulkanAPIVersion12,
		},

		Model: &protocol.ModelDistribution{
			DownloadBytes: 4 * 1024 * 1024 * 1024,
			ContextTokens: 8192,
		},
	}
}

func testVulkanInferenceTelemetry() *protocol.VulkanTelemetry {

	const gib = uint64(1024 * 1024 * 1024)

	return &protocol.VulkanTelemetry{
		Initialized: true,

		MeasuredAt: time.Now().UTC(),

		InstanceAPIVersion: protocol.VulkanAPIVersion12,

		Devices: []protocol.VulkanDevice{
			{
				Index: 2,

				UUID: "GPU-11111111-2222-3333-4444-555555555555",

				DriverUUID: "1234567890abcdef1234567890abcdef",

				Name:     "Test GPU",
				PCIBusID: "0000:01:00.0",

				APIVersion: protocol.VulkanAPIVersion12,

				DeviceType: protocol.VulkanDeviceDiscrete,

				ComputeQueue:             true,
				StorageBuffer16BitAccess: true,

				DeviceLocalBytes: 8 * gib,

				MemoryBudgetSupported: true,

				MemoryBudgetBytes: 7 * gib,
				MemoryUsageBytes:  1 * gib,

				AvailableBudgetBytes: 6 * gib,
			},
		},
	}
}

func TestSelectVulkanInferenceGPU(t *testing.T) {

	resources := testVulkanInferenceResources()
	telemetry := testVulkanInferenceTelemetry()

	selected, err := selectVulkanInferenceGPU(
		resources, telemetry, 1024, telemetry.Devices[0].UUID,
	)

	if err != nil {
		t.Fatal(err)
	}

	if selected.Backend != "Vulkan" ||
		selected.Index != 2 ||
		selected.UUID != telemetry.Devices[0].UUID {

		t.Fatalf("Incorrect Vulkan selection: %+v", selected)
	}
}

func TestVulkanInferenceRejectsInvalidDevices(t *testing.T) {

	cases := map[string]func(*protocol.VulkanTelemetry){

		"Missing memory budget": func(v *protocol.VulkanTelemetry) {
			v.Devices[0].MemoryBudgetSupported = false
		},

		"Insufficient memory": func(v *protocol.VulkanTelemetry) {
			v.Devices[0].AvailableBudgetBytes = 1024
		},

		"Integrated GPU": func(v *protocol.VulkanTelemetry) {
			v.Devices[0].DeviceType = protocol.VulkanDeviceIntegrated
		},

		"Missing storage feature": func(v *protocol.VulkanTelemetry) {
			v.Devices[0].StorageBuffer16BitAccess = false
		},

		"Expired telemetry": func(v *protocol.VulkanTelemetry) {
			v.MeasuredAt = time.Now().Add(-time.Hour)
		},

		"Invalid UUID": func(v *protocol.VulkanTelemetry) {
			v.Devices[0].UUID = "invalid"
		},

		"Invalid index": func(v *protocol.VulkanTelemetry) {
			v.Devices[0].Index = 32
		},

		"Invalid memory budget": func(v *protocol.VulkanTelemetry) {
			v.Devices[0].AvailableBudgetBytes =
				v.Devices[0].DeviceLocalBytes + 1
		},
	}

	for name, modify := range cases {

		t.Run(name, func(t *testing.T) {

			telemetry := testVulkanInferenceTelemetry()

			requestedUUID := telemetry.Devices[0].UUID
			modify(telemetry)

			_, err := selectVulkanInferenceGPU(
				testVulkanInferenceResources(),
				telemetry,
				1024,
				requestedUUID,
			)

			if err == nil {
				t.Fatal("Invalid Vulkan device accepted")
			}
		})
	}
}

func TestVulkanInferenceExplicitUUID(t *testing.T) {

	telemetry := testVulkanInferenceTelemetry()

	second := telemetry.Devices[0]

	second.Index = 4
	second.PCIBusID = "0000:02:00.0"
	second.UUID = "GPU-aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"

	telemetry.Devices = append(
		telemetry.Devices,
		second,
	)

	selected, err := selectVulkanInferenceGPU(
		testVulkanInferenceResources(),
		telemetry,
		1024,
		second.UUID,
	)

	if err != nil {
		t.Fatal(err)
	}

	if selected.Index != 4 ||
		selected.UUID != second.UUID {

		t.Fatal("Explicit Vulkan GPU selection ignored")
	}

	_, err = selectVulkanInferenceGPU(
		testVulkanInferenceResources(),
		telemetry,
		1024,
		"GPU-00000000-0000-0000-0000-000000000001",
	)

	if err == nil {
		t.Fatal("Unavailable requested GPU accepted")
	}
}

func TestVulkanInferenceIdentityRequirements(t *testing.T) {

	cases := []struct {
		name   string
		modify func(*protocol.VulkanTelemetry, *string)
	}{
		{
			"Missing requested UUID",
			func(v *protocol.VulkanTelemetry, id *string) {
				*id = ""
			},
		},
		{
			"Missing PCI",
			func(v *protocol.VulkanTelemetry, id *string) {
				v.Devices[0].PCIBusID = ""
			},
		},
		{
			"Invalid PCI",
			func(v *protocol.VulkanTelemetry, id *string) {
				v.Devices[0].PCIBusID = "unknown"
			},
		},
		{
			"Ambiguous UUID",
			func(v *protocol.VulkanTelemetry, id *string) {
				duplicate := v.Devices[0]
				duplicate.Index = 3
				duplicate.PCIBusID = "0000:02:00.0"

				v.Devices = append(
					v.Devices,
					duplicate,
				)
			},
		},
	}

	for _, tc := range cases {

		t.Run(tc.name, func(t *testing.T) {

			telemetry := testVulkanInferenceTelemetry()

			id := telemetry.Devices[0].UUID

			tc.modify(telemetry, &id)

			_, err := selectVulkanInferenceGPU(
				testVulkanInferenceResources(),
				telemetry,
				1024,
				id,
			)

			if err == nil {
				t.Fatal("Unsafe Vulkan identity accepted")
			}
		})
	}
}
