package main

import (
	"testing"
	"time"
)

func TestPersistentEngineIdentity(t *testing.T) {
	original := inferenceEngineKey{
		DataDir:         "test-data",
		ModelID:         "test-model",
		CatalogSequence: 1,
		RuntimeID:       "test-runtime",
		GPUUUID:         "GPU-11111111-1111-1111-1111-111111111111",
		ContextTokens:   1024,
	}

	cases := map[string]func(*inferenceEngineKey){
		"Different storage": func(k *inferenceEngineKey) {
			k.DataDir = "other-data"
		},
		"Different model": func(k *inferenceEngineKey) {
			k.ModelID = "other-model"
		},
		"Different catalog": func(k *inferenceEngineKey) {
			k.CatalogSequence++
		},
		"Different runtime": func(k *inferenceEngineKey) {
			k.RuntimeID = "other-runtime"
		},
		"Different GPU": func(k *inferenceEngineKey) {
			k.GPUUUID = "GPU-22222222-2222-2222-2222-222222222222"
		},
		"Different context": func(k *inferenceEngineKey) {
			k.ContextTokens = 2048
		},
	}

	if !original.matches(original) {
		t.Fatal("Identical engine rejected")
	}

	for name, modify := range cases {
		t.Run(name, func(t *testing.T) {
			candidate := original
			modify(&candidate)

			if original.matches(candidate) {
				t.Fatal("Incompatible engine accepted")
			}
		})
	}
}

func TestPersistentEngineLifetime(t *testing.T) {
	now := time.Now()

	cases := []struct {
		name     string
		created  time.Time
		lastUsed time.Time
		expected bool
	}{
		{
			"Recently used",
			now.Add(-30 * time.Second),
			now.Add(-5 * time.Second),
			true,
		},
		{
			"Idle timeout",
			now.Add(-2 * time.Minute),
			now.Add(-61 * time.Second),
			false,
		},
		{
			"Maximum lifetime",
			now.Add(-11 * time.Minute),
			now.Add(-5 * time.Second),
			false,
		},
		{
			"Future timestamp",
			now,
			now.Add(time.Second),
			false,
		},
		{
			"Invalid timestamp",
			time.Time{},
			time.Time{},
			false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			actual := engineWithinLifetime(
				tc.created, tc.lastUsed, now,
			)

			if actual != tc.expected {
				t.Fatal("Unexpected lifetime decision", actual)
			}
		})
	}
}

func TestEmptyEngineManagerCleanup(t *testing.T) {
	manager := &inferenceEngineManager{}

	if err := manager.Close(); err != nil {
		t.Fatal(err)
	}

	if err := manager.Close(); err != nil {
		t.Fatal("Repeated cleanup failed", err)
	}
}
