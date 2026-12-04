package main

import "testing"

func TestNVIDIAExtendedDetection(t *testing.T) {
	output := "NVIDIA GeForce RTX 5070 Ti, 16303, 13965, GPU-test, 580.00, 12.0"

	gpus := parseNVIDIAGPUs(output)

	if len(gpus) != 1 {
		t.Fatal("Expected one GPU")
	}

	gpu := gpus[0]

	if gpu.VRAMTotalMB != 16303 ||
		gpu.VRAMFreeMB != 13965 ||
		gpu.DriverVersion != "580.00" ||
		gpu.ComputeCapability != "12.0" ||
		gpu.UUID != "GPU-test" {
		t.Fatalf("Unexpected GPU: %+v", gpu)
	}
}

func TestNVIDIALegacyDetection(t *testing.T) {
	gpus := parseNVIDIAGPUs(
		"NVIDIA GeForce RTX 4070 Laptop GPU, 8188, 5829",
	)

	if len(gpus) != 1 ||
		gpus[0].VRAMFreeMB != 5829 {
		t.Fatal("Legacy GPU detection failed")
	}
}

func TestNVIDIAInvalidDetection(t *testing.T) {
	cases := []string{
		"",
		"invalid",
		"GPU, 8192, 9000",
		"GPU, N/A, N/A",
		"GPU, 0, 0",
	}

	for _, input := range cases {
		if len(parseNVIDIAGPUs(input)) != 0 {
			t.Fatalf("Invalid GPU accepted: %q", input)
		}
	}
}
