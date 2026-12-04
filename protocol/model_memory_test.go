package protocol

import (
	"encoding/json"
	"testing"
)

func TestAttentionKVGeometry(t *testing.T) {

	cases := []struct {
		layers   uint64
		heads    uint64
		key      uint64
		value    uint64
		expected uint64
	}{
		{36, 8, 128, 128, 147456},
		{28, 4, 128, 128, 57344},
		{12, 2, 64, 128, 9216},
		{1, 1, 32, 32, 128},
	}

	for _, c := range cases {

		actual, err := AttentionKVBytesPerToken(
			c.layers,
			c.heads,
			c.key,
			c.value,
			2, 2,
		)

		if err != nil || actual != c.expected {

			t.Fatalf(
				"geometry=%+v expected=%d actual=%d error=%v",
				c, c.expected, actual, err,
			)
		}
	}
}

func TestAttentionKVInvalidGeometry(t *testing.T) {

	cases := [][6]uint64{
		{0, 8, 128, 128, 2, 2},
		{36, 0, 128, 128, 2, 2},
		{36, 8, 0, 128, 2, 2},
		{36, 8, 128, 128, 0, 2},
		{65536, 65536, 65536, 65536, 8, 8},
		{^uint64(0), 8, 128, 128, 2, 2},
	}

	for _, c := range cases {

		if _, err := AttentionKVBytesPerToken(
			c[0], c[1], c[2],
			c[3], c[4], c[5],
		); err == nil {

			t.Fatalf("invalid geometry accepted: %+v", c)
		}
	}
}

func TestDynamicModelMemory(t *testing.T) {

	const mib = uint64(1024 * 1024)

	kv, err := AttentionKVBytesPerToken(
		36, 8, 128, 128, 2, 2,
	)

	if err != nil {
		t.Fatal(err)
	}

	profile := &ModelMemoryProfile{
		Schema:           1,
		WeightsBytes:     2376 * mib,
		KVBytesPerToken:  kv,
		FixedBytes:       32 * mib,
		ContextAlignment: 256,
		CacheTypeK:       "f16",
		CacheTypeV:       "f16",
	}

	cases := []struct {
		context  int
		expected uint64
	}{
		{4096, 2984 * mib},
		{8192, 3560 * mib},
		{16384, 4712 * mib},
		{32768, 7016 * mib},
	}

	for _, c := range cases {

		actual, err := EstimateProfileMemory(
			profile, c.context,
		)

		if err != nil || actual != c.expected {

			t.Fatalf(
				"context=%d expected=%d actual=%d error=%v",
				c.context, c.expected, actual, err,
			)
		}

		t.Logf(
			"context=%d memory=%d MiB",
			c.context, actual/mib,
		)
	}

	a, err := EstimateProfileMemory(profile, 4097)

	if err != nil {
		t.Fatal(err)
	}

	b, err := EstimateProfileMemory(profile, 4352)

	if err != nil || a != b {
		t.Fatal("incorrect context alignment")
	}
}

func TestInvalidModelMemoryProfiles(t *testing.T) {

	valid := ModelMemoryProfile{
		Schema:           1,
		WeightsBytes:     1024,
		KVBytesPerToken:  1024,
		ContextAlignment: 256,
		CacheTypeK:       "f16",
		CacheTypeV:       "f16",
	}

	invalid := []func(*ModelMemoryProfile){
		func(p *ModelMemoryProfile) { p.Schema = 0 },
		func(p *ModelMemoryProfile) { p.WeightsBytes = 0 },
		func(p *ModelMemoryProfile) { p.WeightsBytes = ^uint64(0) },
		func(p *ModelMemoryProfile) { p.KVBytesPerToken = 0 },
		func(p *ModelMemoryProfile) { p.ContextAlignment = 0 },
		func(p *ModelMemoryProfile) { p.ContextAlignment = 3 },
		func(p *ModelMemoryProfile) { p.ContextAlignment = 8192 },
		func(p *ModelMemoryProfile) { p.CacheTypeK = "unknown" },
		func(p *ModelMemoryProfile) { p.FixedBytes = ^uint64(0) },
	}

	for i, mutate := range invalid {

		profile := valid
		mutate(&profile)

		if err := ValidateModelMemoryProfile(
			&profile,
		); err == nil {

			t.Fatalf("invalid profile accepted: %d", i)
		}
	}
}

func TestLegacyModelMemoryCompatibility(t *testing.T) {

	var model ModelDistribution

	if err := json.Unmarshal(
		[]byte(`{"id":"legacy-model"}`),
		&model,
	); err != nil {

		t.Fatal(err)
	}

	if model.MemoryProfile != nil {
		t.Fatal("unexpected memory profile")
	}

	raw, err := json.Marshal(model)

	if err != nil {
		t.Fatal(err)
	}

	var fields map[string]json.RawMessage

	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}

	if _, exists := fields["memory_profile"]; exists {

		t.Fatal("legacy distribution gained an unexpected field")
	}
}
