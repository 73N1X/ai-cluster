package main

import (
	"math"
	"testing"
)

func TestInferenceDurationEstimate(t *testing.T) {

	profile := inferencePerformanceEstimate{
		PromptTokensPerSecond: 1666.59,
		TokensPerSecond:       48.39,
		StartupMS:             2003,
		GenerationMS:          5269,
		DurationMS:            11116,
		PromptTokens:          72,
		GeneratedTokens:       256,
	}

	cold, valid := estimateInferenceDuration(
		profile, 72, 256, false,
	)

	if !valid {
		t.Fatal("Valid cold profile rejected")
	}

	if math.Abs(cold-11116) > 20 {
		t.Fatalf("Unexpected cold estimate: %f", cold)
	}

	warm, valid := estimateInferenceDuration(
		profile, 72, 256, true,
	)

	if !valid {
		t.Fatal("Valid resident profile rejected")
	}

	if math.Abs((cold-warm)-2003) > 0.001 {
		t.Fatal("Incorrect resident startup adjustment")
	}
}

func TestInferenceInvalidPerformance(t *testing.T) {

	for _, rate := range []float64{
		0,
		-1,
		math.NaN(),
		math.Inf(1),
	} {

		profile := inferencePerformanceEstimate{
			PromptTokensPerSecond: rate,
			TokensPerSecond:       48,
			StartupMS:             2000,
			GenerationMS:          5000,
			DurationMS:            10000,
			PromptTokens:          72,
			GeneratedTokens:       256,
		}

		if _, valid := estimateInferenceDuration(
			profile, 72, 256, false,
		); valid {

			t.Fatal("Invalid performance accepted")
		}
	}
}

func TestInferenceMeasuredBackendSelection(t *testing.T) {

	cuda := inferenceCandidate{
		WorkerID:    "worker-a",
		PhysicalKey: "worker-a/pci/0000:01:00.0",
		Backend:     "CUDA",
		Measured:    true,
		EstimatedMS: 11116,
	}

	vulkan := cuda

	vulkan.Backend = "Vulkan"
	vulkan.EstimatedMS = 14652

	candidates := []inferenceCandidate{
		vulkan, cuda,
	}

	physical := selectPhysicalInferenceCandidates(
		candidates,
	)

	if len(physical) != 1 {
		t.Fatal("Physical GPU counted multiple times")
	}

	selected, found := selectBestInferenceCandidate(
		candidates,
	)

	if !found || selected.Backend != "CUDA" {
		t.Fatal("Incorrect backend selection")
	}

	vulkan.Resident = true
	vulkan.EstimatedMS = 9000

	selected, found = selectBestInferenceCandidate(
		[]inferenceCandidate{cuda, vulkan},
	)

	if !found || selected.Backend != "Vulkan" {
		t.Fatal("Faster resident backend ignored")
	}
}

func TestInferenceUnknownPerformanceFallback(t *testing.T) {

	unknown := inferenceCandidate{
		WorkerID:    "worker-a",
		PhysicalKey: "gpu-a",
		Backend:     "CUDA",
		FreeBytes:   8 * 1024 * 1024 * 1024,
	}

	measured := inferenceCandidate{
		WorkerID:    "worker-b",
		PhysicalKey: "gpu-b",
		Backend:     "Vulkan",
		Measured:    true,
		EstimatedMS: 15000,
	}

	selected, found := selectBestInferenceCandidate(
		[]inferenceCandidate{unknown, measured},
	)

	if !found || !selected.Measured {
		t.Fatal("Measured candidate not preferred")
	}

	selected, found = selectBestInferenceCandidate(
		[]inferenceCandidate{unknown},
	)

	if !found || selected.Measured {
		t.Fatal("Unmeasured fallback broken")
	}
}

func TestInferenceSelectionDeterministic(t *testing.T) {

	first := inferenceCandidate{
		WorkerID:    "worker-a",
		PhysicalKey: "gpu-a",
		Backend:     "CUDA",
		Measured:    true,
		EstimatedMS: 10000,
	}

	second := first
	second.WorkerID = "worker-b"
	second.PhysicalKey = "gpu-b"

	for i := 0; i < 100; i++ {

		selected, found := selectBestInferenceCandidate(
			[]inferenceCandidate{second, first},
		)

		if !found || selected.WorkerID != "worker-a" {
			t.Fatal("Non-deterministic assignment")
		}
	}
}

func TestInferenceNoCandidates(t *testing.T) {

	if _, found := selectBestInferenceCandidate(nil); found {
		t.Fatal("Empty candidate set accepted")
	}
}
