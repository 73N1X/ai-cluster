package main

import (
	"ai-cluster/protocol"
	"testing"
)

func TestInferenceMemoryPressure(t *testing.T) {
	const uuid = "GPU-11111111-1111-1111-1111-111111111111"

	cases := []struct {
		name     string
		free     uint64
		total    uint64
		backend  string
		pressure bool
		measured bool
	}{
		{"Normal memory", 2048, 8192, "CUDA", false, true},
		{"At threshold", 1024, 8192, "CUDA", false, true},
		{"Low memory", 512, 8192, "CUDA", true, true},
		{"Exhausted memory", 0, 8192, "CUDA", true, true},
		{"Invalid measurement", 9000, 8192, "CUDA", false, false},
		{"Unknown capacity", 0, 0, "CUDA", false, false},
		{"Different backend", 512, 8192, "Vulkan", false, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gpus := []protocol.GPU{
				{
					UUID:        uuid,
					Backend:     tc.backend,
					VRAMTotalMB: tc.total,
					VRAMFreeMB:  tc.free,
				},
			}

			pressure, measured := inferenceMemoryPressure(
				uuid, gpus,
			)

			if pressure != tc.pressure ||
				measured != tc.measured {

				t.Fatalf(
					"Unexpected pressure decision: %t/%t",
					pressure, measured,
				)
			}
		})
	}
}

func TestInferencePressureMissingDevice(t *testing.T) {
	pressure, measured := inferenceMemoryPressure(
		"GPU-11111111-1111-1111-1111-111111111111",
		nil,
	)

	if pressure || measured {
		t.Fatal("Missing device treated as valid measurement")
	}
}

func TestRetiredInferenceEngine(t *testing.T) {
	engine := &persistentInferenceEngine{}

	if err := engine.close(); err != nil {
		t.Fatal(err)
	}

	if !engine.retired {
		t.Fatal("Closed engine was not retired")
	}

	if engine.alive() {
		t.Fatal("Retired engine reported alive")
	}
}
