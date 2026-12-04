package main

import (
	"testing"
)

func TestSelectVulkanLUIDDevice(t *testing.T) {

	telemetry := testVulkanInferenceTelemetry()

	device := &telemetry.Devices[0]

	device.PCIBusID = ""
	device.LUID = "5408010000000000"
	device.LUIDValid = true
	device.NodeMask = 1

	gpu, err := selectVulkanInferenceGPU(
		testVulkanInferenceResources(),
		telemetry,
		1024,
		device.UUID,
	)

	if err != nil {
		t.Fatal(err)
	}

	identity, valid :=
		selectedVulkanExecutionIdentity(gpu)

	if !valid ||
		identity != "luid/5408010000000000/1" {

		t.Fatal("Incorrect LUID selection")
	}

	if !validResidentVulkanIdentity(gpu, telemetry) {
		t.Fatal("Valid resident LUID rejected")
	}

	device.LUID = "aaaaaaaaaaaaaaaa"

	if validResidentVulkanIdentity(gpu, telemetry) {
		t.Fatal("Changed resident LUID accepted")
	}
}

func TestVulkanLUIDProcessVerification(t *testing.T) {

	const identity = "luid/5408010000000000/1"

	cases := []struct {
		logs     string
		accepted bool
	}{
		{
			"llama_model_load: using device Vulkan0 (AMD Radeon RX 5700 XT) (luid/5408010000000000/1) - 7382 MiB free",
			true,
		},
		{
			"using device Vulkan0 (AMD GPU) (luid/5408010000000000/2) - 7000 MiB free",
			false,
		},
		{
			"using device Vulkan0 (AMD GPU) (luid/aaaaaaaaaaaaaaaa/1) - 7000 MiB free",
			false,
		},
		{
			"using device Vulkan0 (AMD GPU) (unknown id) - 7000 MiB free",
			false,
		},
		{
			"using device Vulkan1 (AMD GPU) (luid/5408010000000000/1) - 7000 MiB free",
			false,
		},
	}

	for _, tc := range cases {

		output := newInferenceOutputBuffer(64 * 1024)

		output.Write([]byte(tc.logs))

		err := verifyVulkanProcessIdentity(
			output, identity,
		)

		if (err == nil) != tc.accepted {
			t.Fatalf(
				"logs=%q expected=%t error=%v",
				tc.logs, tc.accepted, err,
			)
		}
	}
}
