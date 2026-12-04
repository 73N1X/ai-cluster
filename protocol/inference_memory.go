package protocol

import "fmt"

// Operational reserve is separate from model allocations.
// Preserve the existing reserve until backend-specific
// measurements support an adaptive policy.
const inferenceOperationalReserve uint64 = 768 * 1024 * 1024

// Legacy estimate for catalogs without memory profiles.
// This is an approximation, not a verified memory bound.
const legacyKVBytesPerToken uint64 = 128 * 1024

// EstimateSingleGPUInferenceVRAM calculates the estimated
// memory requirement for a single-device inference.
//
// No GPU vendor, commercial device name or model identifier
// participates in the calculation.
func EstimateSingleGPUInferenceVRAM(
	model *ModelDistribution,
	contextTokens int,
) (uint64, error) {

	if model == nil ||
		model.DownloadBytes <= 0 ||
		uint64(model.DownloadBytes) > modelMemoryLimit {

		return 0, fmt.Errorf("invalid model memory resources")
	}

	if contextTokens < MinInferenceContext ||
		contextTokens > MaxInferenceContext ||
		contextTokens > model.ContextTokens {

		return 0, fmt.Errorf("invalid inference memory context")
	}

	var allocations uint64

	if model.MemoryProfile != nil {

		profile := *model.MemoryProfile

		// Artifact size remains a conservative floor
		// for the weight estimate.
		if profile.WeightsBytes < uint64(model.DownloadBytes) {
			profile.WeightsBytes = uint64(model.DownloadBytes)
		}

		required, err := EstimateProfileMemory(
			&profile,
			contextTokens,
		)

		if err != nil {
			return 0, err
		}

		allocations = required

	} else {

		allocations = uint64(model.DownloadBytes) +
			uint64(contextTokens)*legacyKVBytesPerToken
	}

	if allocations >
		modelMemoryLimit-inferenceOperationalReserve {

		return 0, fmt.Errorf("inference memory exceeds limit")
	}

	return allocations + inferenceOperationalReserve, nil
}
