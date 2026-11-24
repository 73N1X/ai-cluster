package main

import (
	"ai-cluster/protocol"
	"testing"
)

func TestExplicitMultiGPUSelection(t *testing.T) {
	const (
		gpuA = "GPU-11111111-1111-1111-1111-111111111111"
		gpuB = "GPU-22222222-2222-2222-2222-222222222222"
		gpuC = "GPU-33333333-3333-3333-3333-333333333333"
	)

	resources := &inferenceResources{
		Model: &protocol.ModelDistribution{
			ID:            "test-model",
			DownloadBytes: 4 * 1024 * 1024 * 1024,
			ContextTokens: 8192,
		},
		Runtime: &protocol.RuntimeDistribution{
			MinComputeMajor:  7,
			MinCUDADriverAPI: 12040,
			CUDAToolkit:      12040,
		},
	}

	compute := &protocol.ComputeTelemetry{
		CUDAInitialized: true,
		CUDADriverAPI:   13040,
		CUDADevices: []protocol.CUDADevice{
			{
				Index:        0,
				UUID:         gpuA,
				Name:         "Device A",
				ComputeMajor: 8,
				ComputeMinor: 9,
				MemoryBytes:  8 * 1024 * inferenceMiB,
			},
			{
				Index:        1,
				UUID:         gpuB,
				Name:         "Device B",
				ComputeMajor: 8,
				ComputeMinor: 6,
				MemoryBytes:  16 * 1024 * inferenceMiB,
			},
		},
	}

	gpus := []protocol.GPU{
		{
			UUID:        gpuA,
			Backend:     "CUDA",
			VRAMTotalMB: 8192,
			VRAMFreeMB:  7000,
		},
		{
			UUID:        gpuB,
			Backend:     "CUDA",
			VRAMTotalMB: 16384,
			VRAMFreeMB:  14000,
		},
	}

	cases := []struct {
		name      string
		requested string
		expected  string
		fail      bool
	}{
		{"Automatic selection", "", gpuB, false},
		{"Explicit GPU A", gpuA, gpuA, false},
		{"Explicit GPU B", gpuB, gpuB, false},
		{"Unknown GPU", gpuC, "", true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			selected, err := selectRequestedInferenceGPU(
				resources,
				compute,
				gpus,
				1024,
				tc.requested,
			)

			if tc.fail {
				if err == nil {
					t.Fatal("Invalid GPU selection accepted")
				}
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if selected.UUID != tc.expected {
				t.Fatalf(
					"Selected %s, expected %s",
					selected.UUID,
					tc.expected,
				)
			}
		})
	}

	gpus[0].VRAMFreeMB = 1024

	if _, err := selectRequestedInferenceGPU(
		resources,
		compute,
		gpus,
		1024,
		gpuA,
	); err == nil {
		t.Fatal("GPU with insufficient VRAM accepted")
	}

	t.Log("No silent fallback to another GPU")
}
