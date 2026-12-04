package main

import (
	"strings"
	"testing"
)

func TestRuntimeProbeCUDADevices(t *testing.T) {
	output := `
ggml_cuda_init: found 1 CUDA devices
Available devices:
  CUDA0: NVIDIA GeForce RTX 5070 Ti (16303 MiB)
`

	devices := parseRuntimeCUDADevices(output)

	if len(devices) != 1 {
		t.Fatal("Expected one CUDA device")
	}

	if !strings.Contains(
		devices[0], "RTX 5070 Ti",
	) {
		t.Fatalf(
			"Unexpected CUDA device: %s",
			devices[0],
		)
	}
}

func TestRuntimeProbeCPUOnly(t *testing.T) {
	output := `
Available devices:
  CPU: CPU backend
  Vulkan0: AMD Radeon RX 5700 XT
`

	if len(parseRuntimeCUDADevices(output)) != 0 {
		t.Fatal("Non-CUDA device accepted")
	}
}

func TestRuntimeProbeMultipleDevices(t *testing.T) {
	output := `
Available devices:
  CUDA0: NVIDIA GeForce RTX 5070 Ti
  CUDA1: NVIDIA GeForce RTX 3080 Ti
  CUDA0: NVIDIA GeForce RTX 5070 Ti
`

	if len(parseRuntimeCUDADevices(output)) != 2 {
		t.Fatal("Incorrect CUDA device count")
	}
}

func TestRuntimeProbeOutputLimit(t *testing.T) {
	output := &runtimeProbeBuffer{
		limit: 16,
	}

	data := []byte(strings.Repeat("x", 100))

	n, err := output.Write(data)

	if err != nil || n != len(data) {
		t.Fatal("Unexpected writer result")
	}

	if output.buffer.Len() != 16 ||
		!output.truncated {
		t.Fatal("Output limit not enforced")
	}
}
