package main

import (
	"ai-cluster/protocol"
	"context"
	"database/sql"
	"strings"
	"time"
)

func loadInferencePerformance(
	ctx context.Context,
	tx *sql.Tx,
	candidate inferenceCandidate,
	modelID string,
	sequence uint64,
	contextTokens int,
) (inferencePerformanceEstimate, bool, error) {

	var profile inferencePerformanceEstimate
	var measuredAt int64

	benchmarkProfile := ""

	for _, workload := range protocol.PerformanceWorkloads() {

		if workload.ContextTokens == contextTokens {
			benchmarkProfile = workload.Profile
			break
		}
	}

	if benchmarkProfile == "" {
		return profile, false, nil
	}

	err := tx.QueryRowContext(ctx, `
        SELECT
            prompt_tokens_per_second,
            tokens_per_second,
            startup_ms,
            generation_ms,
            duration_ms,
            prompt_tokens,
            generated_tokens,
            measured_at

        FROM performance_profiles_v2

        WHERE worker_id = ?
        AND gpu_uuid = ?
        AND backend = ?
        AND runtime_id = ?
        AND model_id = ?
        AND catalog_sequence = ?
        AND driver_api = ?
        AND driver_uuid = ?
        AND driver_version = ?
        AND benchmark_profile = ?
        AND context_tokens = ?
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
		benchmarkProfile,
		contextTokens,
	).Scan(
		&profile.PromptTokensPerSecond,
		&profile.TokensPerSecond,
		&profile.StartupMS,
		&profile.GenerationMS,
		&profile.DurationMS,
		&profile.PromptTokens,
		&profile.GeneratedTokens,
		&measuredAt,
	)

	if err == sql.ErrNoRows {
		return profile, false, nil
	}

	if err != nil {
		return profile, false, err
	}

	now := time.Now()
	timestamp := time.Unix(measuredAt, 0)

	if timestamp.After(now) ||
		now.Sub(timestamp) >= performanceProfileTTL {

		return profile, false, nil
	}

	return profile, true, nil
}

func scoreInferenceCandidate(
	ctx context.Context,
	tx *sql.Tx,
	candidate *inferenceCandidate,
	modelID string,
	sequence uint64,
	request *protocol.InferenceRequest,
) error {

	candidate.Measured = false
	candidate.EstimatedMS = 0
	candidate.PerformanceSource = ""
	candidate.PerformanceSamples = 0

	// Approximation until the Master supports
	// model-specific tokenization.
	promptTokens := (protocol.InferenceInputBytes(request) + 3) / 4
	promptTokens += 32

	if promptTokens <= 0 {
		promptTokens = 1
	}

	if promptTokens >= request.ContextTokens {
		promptTokens = request.ContextTokens - 1
	}

	if promptTokens <= 0 {
		return nil
	}

	generatedTokens := request.MaxTokens

	if remaining := request.ContextTokens - promptTokens; generatedTokens > remaining {

		generatedTokens = remaining
	}

	if generatedTokens <= 0 {
		return nil
	}

	samples, err := loadAdaptivePerformanceSamples(
		ctx,
		tx,
		*candidate,
		modelID,
		sequence,
		request.ContextTokens,
		promptTokens,
		request.Stream,
	)

	if err != nil {
		return err
	}

	estimated, count, valid := estimateAdaptivePerformance(
		samples,
		promptTokens,
		generatedTokens,
		candidate.Resident,
	)

	if valid {

		candidate.Measured = true
		candidate.EstimatedMS = estimated
		candidate.PerformanceSource = "observations"
		candidate.PerformanceSamples = count

		return nil
	}

	profile, found, err := loadInferencePerformance(
		ctx,
		tx,
		*candidate,
		modelID,
		sequence,
		request.ContextTokens,
	)

	if err != nil {
		return err
	}

	if !found {
		return nil
	}

	estimated, valid = estimateInferenceDuration(
		profile,
		promptTokens,
		generatedTokens,
		candidate.Resident,
	)

	if valid {

		candidate.Measured = true
		candidate.EstimatedMS = estimated
		candidate.PerformanceSource = "benchmark"
		candidate.PerformanceSamples = 1
	}

	return nil
}
