package main

import (
	"ai-cluster/protocol"
	"strings"
	"testing"
)

func TestInferenceGPUSelection(t *testing.T) {

	resources := &inferenceResources{
		Runtime: &protocol.RuntimeDistribution{
			CUDAToolkit:      12040,
			MinCUDADriverAPI: 12040,
			MinComputeMajor:  8,
		},

		Model: &protocol.ModelDistribution{
			DownloadBytes: 4683073536,
			ContextTokens: 32768,
		},
	}

	compute := &protocol.ComputeTelemetry{
		CUDAInitialized: true,
		CUDADriverAPI:   13040,

		CUDADevices: []protocol.CUDADevice{
			{
				Index:        0,
				UUID:         "GPU-4070",
				Name:         "RTX 4070 Laptop",
				ComputeMajor: 8,
				ComputeMinor: 9,
				MemoryBytes:  8585216000,
			},
			{
				Index:        1,
				UUID:         "GPU-3080",
				Name:         "RTX 3080 Ti",
				ComputeMajor: 8,
				ComputeMinor: 6,
				MemoryBytes:  12 * 1024 * 1024 * 1024,
			},
			{
				Index:        2,
				UUID:         "GPU-5070",
				Name:         "RTX 5070 Ti",
				ComputeMajor: 12,
				MemoryBytes:  16 * 1024 * 1024 * 1024,
			},
		},
	}

	gpus := []protocol.GPU{
		{
			UUID:        "GPU-4070",
			Backend:     "CUDA",
			VRAMTotalMB: 8188,
			VRAMFreeMB:  7000,
		},
		{
			UUID:        "GPU-3080",
			Backend:     "CUDA",
			VRAMTotalMB: 12288,
			VRAMFreeMB:  10000,
		},
		{
			UUID:        "GPU-5070",
			Backend:     "CUDA",
			VRAMTotalMB: 16384,
			VRAMFreeMB:  15000,
		},
	}

	selected, err := selectInferenceGPU(
		resources,
		compute,
		gpus,
		2048,
	)

	if err != nil {
		t.Fatal(err)
	}

	if selected.UUID != "GPU-3080" {
		t.Fatal(
			"Incorrect compatible GPU selected:",
			selected.UUID,
		)
	}

	t.Log("Best compatible GPU:", selected.Name)
	t.Log("Incompatible Blackwell runtime excluded")

	gpus[1].VRAMFreeMB = 1024

	selected, err = selectInferenceGPU(
		resources,
		compute,
		gpus,
		2048,
	)

	if err != nil {
		t.Fatal(err)
	}

	if selected.UUID != "GPU-4070" {
		t.Fatal("GPU fallback failed")
	}

	t.Log("Fallback GPU:", selected.Name)

	environment := inferenceProcessEnvironment(
		"C:/AICluster/runtime",
		selected,
	)

	found := false

	for _, value := range environment {
		if value == "CUDA_VISIBLE_DEVICES="+selected.UUID {
			found = true
		}
	}

	if !found {
		t.Fatal("GPU isolation missing")
	}

	t.Log("CUDA device isolated by UUID")

	gpus[0].VRAMFreeMB = 1024

	_, err = selectInferenceGPU(
		resources,
		compute,
		gpus,
		2048,
	)

	if err == nil ||
		!strings.Contains(
			err.Error(),
			"sufficient free VRAM",
		) {
		t.Fatal("Insufficient VRAM accepted")
	}

	t.Log("GPU memory exhaustion correctly rejected")

	resources.Runtime.CUDAToolkit = 13050
	resources.Runtime.MinCUDADriverAPI = 13050
	compute.CUDADriverAPI = 13050

	selected, err = selectInferenceGPU(
		resources,
		compute,
		gpus,
		2048,
	)

	if err != nil ||
		selected == nil ||
		selected.UUID != "GPU-5070" {
		t.Fatal("Blackwell selection failed", err)
	}

	t.Log("Blackwell selected with compatible runtime")
}
