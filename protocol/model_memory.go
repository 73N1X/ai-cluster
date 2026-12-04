package protocol

import "fmt"

const modelMemoryMiB uint64 = 1024 * 1024
const modelMemoryLimit uint64 = 512 * 1024 * 1024 * 1024

// ModelMemoryProfile describes the memory requirements
// of an authorized model under a specific cache layout.
//
// Values originate from model metadata and validated
// runtime measurements, never from commercial GPU names.
type ModelMemoryProfile struct {
	Schema int `json:"schema"`

	WeightsBytes uint64 `json:"weights_bytes"`

	KVBytesPerToken uint64 `json:"kv_bytes_per_token"`

	FixedBytes uint64 `json:"fixed_bytes"`

	ContextAlignment int `json:"context_alignment"`

	CacheTypeK string `json:"cache_type_k"`
	CacheTypeV string `json:"cache_type_v"`
}

func ValidateModelMemoryProfile(
	profile *ModelMemoryProfile,
) error {

	if profile == nil {
		return fmt.Errorf("missing model memory profile")
	}

	if profile.Schema != 1 {
		return fmt.Errorf("unsupported memory profile schema")
	}

	if profile.WeightsBytes == 0 ||
		profile.WeightsBytes > modelMemoryLimit {

		return fmt.Errorf("invalid model weight memory")
	}

	if profile.KVBytesPerToken == 0 ||
		profile.KVBytesPerToken > 64*modelMemoryMiB {

		return fmt.Errorf("invalid KV memory per token")
	}

	if profile.FixedBytes > modelMemoryLimit {
		return fmt.Errorf("invalid fixed memory")
	}

	alignment := profile.ContextAlignment

	if alignment <= 0 ||
		alignment > 4096 ||
		alignment&(alignment-1) != 0 {

		return fmt.Errorf("invalid context alignment")
	}

	// Initially support only the cache representation
	// validated by the current inference runtimes.
	if profile.CacheTypeK != "f16" ||
		profile.CacheTypeV != "f16" {

		return fmt.Errorf("unsupported KV cache representation")
	}

	return nil
}

// EstimateProfileMemory estimates model allocations.
// Operational device headroom is deliberately excluded
// and must be evaluated separately by the admission layer.
func EstimateProfileMemory(
	profile *ModelMemoryProfile,
	contextTokens int,
) (uint64, error) {

	if err := ValidateModelMemoryProfile(
		profile,
	); err != nil {

		return 0, err
	}

	if contextTokens <= 0 ||
		contextTokens > 2_097_152 {

		return 0, fmt.Errorf("invalid memory context")
	}

	context := uint64(contextTokens)
	alignment := uint64(profile.ContextAlignment)

	context = ((context + alignment - 1) /
		alignment) * alignment

	if context > modelMemoryLimit/profile.KVBytesPerToken {

		return 0, fmt.Errorf("KV memory exceeds limit")
	}

	kv := context * profile.KVBytesPerToken

	total := profile.WeightsBytes +
		profile.FixedBytes + kv

	if total > modelMemoryLimit {
		return 0, fmt.Errorf("model memory exceeds limit")
	}

	return total, nil
}

// AttentionKVBytesPerToken computes the theoretical
// cache size for uniform conventional attention layers.
//
// Hybrid, recurrent, sliding-window and other specialized
// architectures require an appropriate memory profiler.
func AttentionKVBytesPerToken(
	layers uint64,
	kvHeads uint64,
	keyLength uint64,
	valueLength uint64,
	keyElementBytes uint64,
	valueElementBytes uint64,
) (uint64, error) {

	values := []uint64{
		layers,
		kvHeads,
		keyLength,
		valueLength,
	}

	for _, value := range values {

		if value == 0 || value > 65536 {
			return 0, fmt.Errorf("invalid attention geometry")
		}
	}

	if keyElementBytes == 0 ||
		keyElementBytes > 8 ||
		valueElementBytes == 0 ||
		valueElementBytes > 8 {

		return 0, fmt.Errorf("invalid cache element size")
	}

	perHead := keyLength*keyElementBytes +
		valueLength*valueElementBytes

	limit := uint64(64 * modelMemoryMiB)

	if layers > limit/kvHeads {
		return 0, fmt.Errorf("attention geometry exceeds limit")
	}

	units := layers * kvHeads

	if units > limit/perHead {
		return 0, fmt.Errorf("KV memory exceeds limit")
	}

	return units * perHead, nil
}
