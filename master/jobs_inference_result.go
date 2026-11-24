package main

import (
	"ai-cluster/protocol"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"
)

func validInferenceResultMetric(
	value float64,
) bool {
	return !math.IsNaN(value) &&
		!math.IsInf(value, 0) &&
		value >= 0 &&
		value <= 1e9
}

func validateInferenceJobResult(
	job *protocol.Job,
	result *protocol.JobResult,
) error {

	if job == nil ||
		result == nil ||
		job.Type != protocol.JobInference ||
		job.ID != result.JobID {
		return fmt.Errorf("invalid inference job identity")
	}

	if result.Runtime != nil ||
		result.Model != nil ||
		result.Throughput != nil {
		return fmt.Errorf("unexpected inference result payload")
	}

	switch result.Status {

	case protocol.JobRunning:

		if result.Inference != nil ||
			result.Error != "" {
			return fmt.Errorf("invalid running inference result")
		}

		return nil

	case protocol.JobFailed:

		if result.Inference != nil ||
			strings.TrimSpace(result.Error) == "" {
			return fmt.Errorf("invalid failed inference result")
		}

		return nil

	case protocol.JobCompleted:

	default:
		return fmt.Errorf("invalid inference result status")
	}

	if err := protocol.ValidateInferenceRequest(
		job.Inference,
	); err != nil {
		return err
	}

	output := result.Inference

	if output == nil ||
		result.Error != "" {
		return fmt.Errorf("missing completed inference result")
	}

	if output.ModelID != job.ModelID ||
		output.RuntimeID == "" ||
		len(output.RuntimeID) > 128 {
		return fmt.Errorf("invalid inference resource identity")
	}

	if !utf8.ValidString(output.Text) ||
		strings.TrimSpace(output.Text) == "" ||
		len(output.Text) > protocol.MaxInferenceOutputBytes {
		return fmt.Errorf("invalid inference output")
	}

	if output.ContextTokens !=
		job.Inference.ContextTokens {
		return fmt.Errorf("inference context mismatch")
	}

	if output.PromptTokens <= 0 ||
		output.PromptTokens > output.ContextTokens ||
		output.GeneratedTokens <= 0 ||
		output.GeneratedTokens > job.Inference.MaxTokens ||
		output.PromptTokens+output.GeneratedTokens >
			output.ContextTokens {
		return fmt.Errorf("invalid inference token accounting")
	}

	if output.DurationMS <= 0 ||
		output.DurationMS > job.ExpiresAt.Sub(job.CreatedAt).Milliseconds() ||
		output.StartupMS < 0 ||
		output.GenerationMS < 0 ||
		output.StartupMS > output.DurationMS ||
		output.GenerationMS > output.DurationMS ||
		output.StartupMS+output.GenerationMS > output.DurationMS {
		return fmt.Errorf("invalid inference duration")
	}

	if !validInferenceResultMetric(
		output.TokensPerSecond,
	) ||
		!validInferenceResultMetric(
			output.PromptTokensPerSecond,
		) {
		return fmt.Errorf("invalid inference performance metrics")
	}

	if output.FinishReason != "stop" &&
		output.FinishReason != "length" {
		return fmt.Errorf("invalid inference finish reason")
	}

	return nil
}
