package main

import (
	"math"
	"testing"
)

func TestAdaptivePerformanceMedian(t *testing.T) {

	cases := []struct {
		Values   []float64
		Expected float64
	}{
		{nil, 0},
		{[]float64{10}, 10},
		{[]float64{1000, 10, 20}, 20},
		{[]float64{40, 10, 30, 20}, 25},
	}

	for _, tc := range cases {

		actual := adaptiveMedian(tc.Values)

		if actual != tc.Expected {
			t.Fatalf(
				"median=%f expected=%f",
				actual,
				tc.Expected,
			)
		}
	}
}

func TestAdaptivePerformanceEstimation(t *testing.T) {

	sample := adaptivePerformanceSample{
		Profile: inferencePerformanceEstimate{
			PromptTokensPerSecond: 1024,
			TokensPerSecond:       128,

			StartupMS:    1000,
			GenerationMS: 2000,
			DurationMS:   5500,

			PromptTokens:    2048,
			GeneratedTokens: 256,
		},
	}

	samples := []adaptivePerformanceSample{
		sample, sample, sample,
	}

	estimated, count, valid :=
		estimateAdaptivePerformance(
			samples, 2048, 256, false,
		)

	if !valid ||
		count != 3 ||
		math.Abs(estimated-5500) > 0.001 {

		t.Fatalf(
			"unexpected estimate=%f samples=%d valid=%v",
			estimated, count, valid,
		)
	}

	// Insufficient sample count.

	if _, _, valid := estimateAdaptivePerformance(
		samples[:2], 2048, 256, false,
	); valid {

		t.Fatal("insufficient evidence accepted")
	}

	// Incompatible prompt workload.

	if _, _, valid := estimateAdaptivePerformance(
		samples, 16000, 256, false,
	); valid {

		t.Fatal("incompatible workload accepted")
	}

	// Warm/cold isolation.

	if _, _, valid := estimateAdaptivePerformance(
		samples, 2048, 256, true,
	); valid {

		t.Fatal("cold sample used as warm observation")
	}

	// Short generations are not reliable samples.

	short := sample
	short.Profile.GeneratedTokens = 7

	if _, _, valid := estimateAdaptivePerformance(
		[]adaptivePerformanceSample{
			short, short, short,
		},
		2048, 256, false,
	); valid {

		t.Fatal("short generations accepted")
	}
}

func TestAdaptivePerformanceOutlierResistance(t *testing.T) {

	normal := adaptivePerformanceSample{
		Profile: inferencePerformanceEstimate{
			PromptTokensPerSecond: 1000,
			TokensPerSecond:       100,

			StartupMS:    1000,
			GenerationMS: 2000,
			DurationMS:   5000,

			PromptTokens:    1000,
			GeneratedTokens: 200,
		},
	}

	outlier := normal
	outlier.Profile.DurationMS = 100000

	estimated, count, valid :=
		estimateAdaptivePerformance(
			[]adaptivePerformanceSample{
				normal,
				outlier,
				normal,
			},
			1000,
			200,
			false,
		)

	if !valid || count != 3 || estimated != 5000 {
		t.Fatal("outlier distorted median estimate")
	}
}
