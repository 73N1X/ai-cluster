package protocol

import "testing"

func TestSingleGPUProfileAdmission(t *testing.T) {

	const mib = uint64(1024 * 1024)

	model := &ModelDistribution{
		ID:            "arbitrary-model",
		DownloadBytes: int64(2048 * mib),
		ContextTokens: 32768,

		MemoryProfile: &ModelMemoryProfile{
			Schema:           1,
			WeightsBytes:     2048 * mib,
			KVBytesPerToken:  144 * 1024,
			FixedBytes:       64 * mib,
			ContextAlignment: 256,
			CacheTypeK:       "f16",
			CacheTypeV:       "f16",
		},
	}

	cases := []struct {
		context  int
		expected uint64
	}{
		{4096, 3456 * mib},
		{8192, 4032 * mib},
		{16384, 5184 * mib},
		{32768, 7488 * mib},
	}

	for _, c := range cases {

		required, err := EstimateSingleGPUInferenceVRAM(
			model,
			c.context,
		)

		if err != nil || required != c.expected {

			t.Fatalf(
				"context=%d expected=%d actual=%d error=%v",
				c.context, c.expected, required, err,
			)
		}

		t.Logf(
			"context=%d required=%d MiB",
			c.context, required/mib,
		)
	}
}

func TestSingleGPUModelIdentityIndependence(t *testing.T) {

	model := &ModelDistribution{
		ID:            "first-model",
		DownloadBytes: 2048 * 1024 * 1024,
		ContextTokens: 32768,

		MemoryProfile: &ModelMemoryProfile{
			Schema:           1,
			WeightsBytes:     2048 * 1024 * 1024,
			KVBytesPerToken:  65536,
			FixedBytes:       32 * 1024 * 1024,
			ContextAlignment: 256,
			CacheTypeK:       "f16",
			CacheTypeV:       "f16",
		},
	}

	first, err := EstimateSingleGPUInferenceVRAM(
		model, 8192,
	)

	if err != nil {
		t.Fatal(err)
	}

	model.ID = "completely-different-model"

	second, err := EstimateSingleGPUInferenceVRAM(
		model, 8192,
	)

	if err != nil || first != second {

		t.Fatal("commercial model identity affected estimate")
	}
}

func TestSingleGPULegacyMemoryCompatibility(t *testing.T) {

	model := &ModelDistribution{
		ID:            "legacy-model",
		DownloadBytes: 2048 * 1024 * 1024,
		ContextTokens: 32768,
	}

	required, err := EstimateSingleGPUInferenceVRAM(
		model, 4096,
	)

	expected := uint64(model.DownloadBytes) +
		768*1024*1024 +
		4096*128*1024

	if err != nil || required != expected {

		t.Fatalf(
			"legacy estimate changed: expected=%d actual=%d error=%v",
			expected, required, err,
		)
	}
}

func TestSingleGPUInvalidMemoryAdmission(t *testing.T) {

	if _, err := EstimateSingleGPUInferenceVRAM(
		nil, 4096,
	); err == nil {

		t.Fatal("nil model accepted")
	}

	model := &ModelDistribution{
		DownloadBytes: 1024,
		ContextTokens: 8192,
	}

	for _, context := range []int{
		-1, 0, 16384, MaxInferenceContext + 1,
	} {

		if _, err := EstimateSingleGPUInferenceVRAM(
			model, context,
		); err == nil {

			t.Fatalf("invalid context accepted: %d", context)
		}
	}

	model.MemoryProfile = &ModelMemoryProfile{
		Schema: 999,
	}

	if _, err := EstimateSingleGPUInferenceVRAM(
		model, 4096,
	); err == nil {

		t.Fatal("invalid profile silently accepted")
	}
}
