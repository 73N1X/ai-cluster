package main

import (
	"math"
)

type inferencePerformanceEstimate struct {
	PromptTokensPerSecond float64
	TokensPerSecond       float64

	StartupMS    int64
	GenerationMS int64
	DurationMS   int64

	PromptTokens    int
	GeneratedTokens int
}

type inferenceCandidate struct {
	WorkerID  string
	GPUUUID   string
	Backend   string
	RuntimeID string

	DriverAPI     int
	DriverUUID    string
	DriverVersion uint32

	PhysicalKey string

	FreeBytes  uint64
	TotalBytes uint64

	Resident bool
	Measured bool

	EstimatedMS        float64
	PerformanceSource  string
	PerformanceSamples int
}

func estimateInferenceDuration(
	profile inferencePerformanceEstimate,
	promptTokens int,
	generatedTokens int,
	resident bool,
) (float64, bool) {

	if promptTokens <= 0 ||
		generatedTokens <= 0 ||
		profile.PromptTokens <= 0 ||
		profile.GeneratedTokens <= 0 ||
		profile.StartupMS < 0 ||
		profile.GenerationMS <= 0 ||
		profile.DurationMS <= 0 ||
		profile.StartupMS > profile.DurationMS ||
		profile.GenerationMS >
			profile.DurationMS-profile.StartupMS ||
		!validInferenceResultMetric(
			profile.PromptTokensPerSecond,
		) ||
		!validInferenceResultMetric(
			profile.TokensPerSecond,
		) ||
		profile.PromptTokensPerSecond <= 0 ||
		profile.TokensPerSecond <= 0 {

		return 0, false
	}

	startup := float64(profile.StartupMS)

	if resident {
		startup = 0
	}

	referencePromptMS :=
		float64(profile.PromptTokens) /
			profile.PromptTokensPerSecond * 1000

	overhead := float64(
		profile.DurationMS-
			profile.StartupMS-
			profile.GenerationMS,
	) - referencePromptMS

	if overhead < 0 {
		overhead = 0
	}

	promptMS :=
		float64(promptTokens) /
			profile.PromptTokensPerSecond * 1000

	generationMS :=
		float64(profile.GenerationMS) *
			float64(generatedTokens) /
			float64(profile.GeneratedTokens)

	total := startup + overhead +
		promptMS + generationMS

	if math.IsNaN(total) ||
		math.IsInf(total, 0) ||
		total <= 0 {

		return 0, false
	}

	return total, true
}

func betterInferenceCandidate(
	candidate inferenceCandidate,
	current inferenceCandidate,
) bool {

	// Prefer actual measurements over unknown performance.
	if candidate.Measured != current.Measured {
		return candidate.Measured
	}

	if candidate.Measured &&
		candidate.EstimatedMS != current.EstimatedMS {

		return candidate.EstimatedMS <
			current.EstimatedMS
	}

	// When performance is unknown or equivalent,
	// prefer preserving an already loaded engine.
	if candidate.Resident != current.Resident {
		return candidate.Resident
	}

	if candidate.FreeBytes != current.FreeBytes {
		return candidate.FreeBytes >
			current.FreeBytes
	}

	if candidate.WorkerID != current.WorkerID {
		return candidate.WorkerID < current.WorkerID
	}

	if candidate.PhysicalKey != current.PhysicalKey {
		return candidate.PhysicalKey <
			current.PhysicalKey
	}

	if candidate.Backend != current.Backend {
		return candidate.Backend < current.Backend
	}

	if candidate.RuntimeID != current.RuntimeID {
		return candidate.RuntimeID < current.RuntimeID
	}

	return candidate.GPUUUID < current.GPUUUID
}
