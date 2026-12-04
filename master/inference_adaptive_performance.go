package main

import (
	"context"
	"database/sql"
	"math"
	"sort"
	"strings"
	"time"
)

const (
	adaptiveObservationLimit       = 64
	adaptiveMinimumSamples         = 3
	adaptiveMinimumGeneratedTokens = 64
	adaptiveObservationTTL         = 24 * time.Hour
)

type adaptivePerformanceSample struct {
	Profile  inferencePerformanceEstimate
	Resident bool
}

func adaptivePromptComparable(
	observed int,
	requested int,
) bool {

	if observed <= 0 || requested <= 0 {
		return false
	}

	ratio := float64(observed) / float64(requested)

	return ratio >= 0.5 && ratio <= 2.0
}

func adaptiveMedian(values []float64) float64 {

	if len(values) == 0 {
		return 0
	}

	sorted := append([]float64(nil), values...)

	sort.Float64s(sorted)

	middle := len(sorted) / 2

	if len(sorted)%2 != 0 {
		return sorted[middle]
	}

	return (sorted[middle-1] + sorted[middle]) / 2
}

func estimateAdaptivePerformance(
	samples []adaptivePerformanceSample,
	promptTokens int,
	generatedTokens int,
	resident bool,
) (float64, int, bool) {

	estimates := make([]float64, 0, len(samples))

	for _, sample := range samples {

		profile := sample.Profile

		if sample.Resident != resident {
			continue
		}

		if profile.GeneratedTokens <
			adaptiveMinimumGeneratedTokens {

			continue
		}

		if !adaptivePromptComparable(
			profile.PromptTokens,
			promptTokens,
		) {
			continue
		}

		estimated, valid := estimateInferenceDuration(
			profile,
			promptTokens,
			generatedTokens,
			resident,
		)

		if !valid {
			continue
		}

		estimates = append(estimates, estimated)
	}

	count := len(estimates)

	if count < adaptiveMinimumSamples {
		return 0, count, false
	}

	estimated := adaptiveMedian(estimates)

	if estimated <= 0 ||
		math.IsNaN(estimated) ||
		math.IsInf(estimated, 0) {

		return 0, count, false
	}

	return estimated, count, true
}

func loadAdaptivePerformanceSamples(
	ctx context.Context,
	tx *sql.Tx,
	candidate inferenceCandidate,
	modelID string,
	sequence uint64,
	contextTokens int,
	promptTokens int,
	streaming bool,
) ([]adaptivePerformanceSample, error) {

	now := time.Now()

	rows, err := tx.QueryContext(ctx, `
        SELECT
            prompt_tokens_per_second,
            tokens_per_second,
            startup_ms,
            generation_ms,
            duration_ms,
            prompt_tokens,
            generated_tokens,
            engine_reused

        FROM performance_observations

        WHERE worker_id = ?
        AND gpu_uuid = ?
        AND backend = ?
        AND runtime_id = ?
        AND model_id = ?
        AND catalog_sequence = ?
        AND driver_api = ?
        AND driver_uuid = ?
        AND driver_version = ?
        AND context_tokens = ?
        AND generated_tokens >= ?
        AND engine_reused = ?
        AND streaming = ?
        AND prompt_tokens >= ?
        AND prompt_tokens <= ?
        AND measured_at >= ?
        AND measured_at <= ?

        ORDER BY measured_at DESC, job_id
        LIMIT ?
    `,
		candidate.WorkerID,
		strings.ToLower(candidate.GPUUUID),
		candidate.Backend,
		candidate.RuntimeID,
		modelID,
		sequence,
		candidate.DriverAPI,
		strings.ToLower(candidate.DriverUUID),
		candidate.DriverVersion,
		contextTokens,
		adaptiveMinimumGeneratedTokens,
		candidate.Resident,
		streaming,
		(promptTokens+1)/2,
		promptTokens*2,
		now.Add(-adaptiveObservationTTL).Unix(),
		now.Unix(),
		adaptiveObservationLimit,
	)

	if err != nil {
		return nil, err
	}

	defer rows.Close()

	samples := make([]adaptivePerformanceSample, 0)

	for rows.Next() {

		var sample adaptivePerformanceSample

		profile := &sample.Profile

		if err := rows.Scan(
			&profile.PromptTokensPerSecond,
			&profile.TokensPerSecond,
			&profile.StartupMS,
			&profile.GenerationMS,
			&profile.DurationMS,
			&profile.PromptTokens,
			&profile.GeneratedTokens,
			&sample.Resident,
		); err != nil {

			return nil, err
		}

		samples = append(samples, sample)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return samples, nil
}
