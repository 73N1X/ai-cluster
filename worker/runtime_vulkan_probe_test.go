package main

import "testing"

func TestParseRuntimeVulkanDevices(t *testing.T) {

	output := `
ggml_vulkan: Found 2 Vulkan devices
Available devices:
  Vulkan0: AMD Radeon RX 5700 XT (8176 MiB)
  Vulkan1: NVIDIA GeForce RTX 4070 (8188 MiB)
  Vulkan0: AMD Radeon RX 5700 XT (8176 MiB)
  CUDA0: NVIDIA GeForce RTX 4070
`

	devices := parseRuntimeBackendDevices(
		"Vulkan", output,
	)

	if len(devices) != 2 {
		t.Fatalf(
			"Expected 2 Vulkan devices, received %d",
			len(devices),
		)
	}

	if devices[0] !=
		"Vulkan0: AMD Radeon RX 5700 XT (8176 MiB)" {

		t.Fatal("Incorrect Vulkan device identity")
	}
}

func TestRuntimeBackendIsolation(t *testing.T) {

	cuda := "  CUDA0: NVIDIA GPU"
	vulkan := "  Vulkan0: Vulkan GPU"

	if len(parseRuntimeBackendDevices("CUDA", vulkan)) != 0 {
		t.Fatal("Vulkan accepted as CUDA")
	}

	if len(parseRuntimeBackendDevices("Vulkan", cuda)) != 0 {
		t.Fatal("CUDA accepted as Vulkan")
	}

	if len(parseRuntimeBackendDevices("Unknown", cuda)) != 0 {
		t.Fatal("Unknown runtime backend accepted")
	}
}
