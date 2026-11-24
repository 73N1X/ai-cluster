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

	if output != nil && output.Distributed != nil {
		return fmt.Errorf("unexpected distributed inference result")
	}

	if output == nil ||
		result.Error != "" {
		return fmt.Errorf("missing completed inference result")
	}

	if output.ModelID != job.ModelID ||
		output.RuntimeID == "" ||
		len(output.RuntimeID) > 128 {
		return fmt.Errorf("invalid inference resource identity")
	}

	if job.Inference.GPUUUID != "" &&
		!strings.EqualFold(
			output.GPUUUID,
			job.Inference.GPUUUID,
		) {
		return fmt.Errorf("inference GPU assignment mismatch")
	}

	if job.Inference.RuntimeID != "" &&
		output.RuntimeID != job.Inference.RuntimeID {

		return fmt.Errorf(
			"inference runtime assignment mismatch",
		)
	}

	if len(job.Inference.ShardGPUUUIDs) != 0 {

		if err := validateShardedInferenceResult(
			job, output,
		); err != nil {
			return err
		}

	} else {

		if output.ShardPlan != nil ||
			len(output.ShardMeasurements) != 0 {

			return fmt.Errorf(
				"unexpected sharding result",
			)
		}

		switch job.Inference.Backend {

		case "Vulkan":

			if err := validateVulkanInferenceResult(
				job,
				output,
			); err != nil {
				return err
			}

		case "", "CUDA":

			if output.Backend != "" &&
				output.Backend != "CUDA" {

				return fmt.Errorf(
					"unexpected inference backend",
				)
			}

			if output.VulkanAPIVersion != 0 ||
				output.VulkanDriverVersion != 0 ||
				output.VulkanDriverUUID != "" ||
				output.VulkanModelBufferBytes != 0 ||
				output.VulkanKVBufferBytes != 0 ||
				output.VulkanComputeBufferBytes != 0 {

				return fmt.Errorf(
					"unexpected Vulkan measurements in CUDA result",
				)
			}

			if output.CUDAModelBufferBytes != 0 &&
				(output.GPUUUID == "" ||
					output.CUDAModelBufferBytes > output.VRAMTotalBytes) {
				return fmt.Errorf("invalid CUDA model buffer measurement")
			}

			if output.CUDAKVBufferBytes != 0 ||
				output.CUDAComputeBufferBytes != 0 {

				if output.GPUUUID == "" ||
					output.CUDAModelBufferBytes == 0 ||
					output.CUDAKVBufferBytes > output.VRAMTotalBytes ||
					output.CUDAComputeBufferBytes > output.VRAMTotalBytes ||
					output.VRAMTotalBytes > 16*1024*1024*1024*1024 {

					return fmt.Errorf(
						"invalid CUDA memory measurements",
					)
				}

				if output.CUDAModelBufferBytes+
					output.CUDAKVBufferBytes+
					output.CUDAComputeBufferBytes >
					output.VRAMTotalBytes {

					return fmt.Errorf(
						"CUDA buffer measurements exceed device capacity",
					)
				}
			}

			if output.GPUUUID != "" {
				if !cudaDeviceUUID.MatchString(output.GPUUUID) {
					return fmt.Errorf("invalid inference GPU UUID")
				}

				if output.CUDADriverAPI <= 0 ||
					output.CUDADriverAPI > 100000 {
					return fmt.Errorf("invalid inference CUDA driver")
				}

				if output.VRAMTotalBytes == 0 ||
					output.VRAMTotalBytes > 16*1024*1024*1024*1024 ||
					output.VRAMFreeBeforeBytes > output.VRAMTotalBytes ||
					output.VRAMEstimatedBytes == 0 ||
					output.VRAMEstimatedBytes > output.VRAMFreeBeforeBytes {
					return fmt.Errorf("invalid inference VRAM accounting")
				}

				if output.ModelCatalogSequence == 0 ||
					output.ModelCatalogSequence != job.CatalogSequence {
					return fmt.Errorf("invalid inference catalog identity")
				}
			} else if output.CUDADriverAPI != 0 ||
				output.VRAMTotalBytes != 0 ||
				output.VRAMFreeBeforeBytes != 0 ||
				output.VRAMEstimatedBytes != 0 ||
				output.ModelCatalogSequence != 0 {
				return fmt.Errorf("incomplete inference GPU identity")
			}

		default:
			return fmt.Errorf(
				"unsupported inference result backend",
			)
		}

	}

	if output.EngineAgeMS < 0 ||
		output.EngineAgeMS > 30*60*1000 {
		return fmt.Errorf("invalid inference engine age")
	}

	if output.EngineReused &&
		(output.StartupMS != 0 ||
			output.EngineAgeMS <= 0) {
		return fmt.Errorf("invalid warm inference metrics")
	}

	if err := validatePerformanceResult(
		job, output,
	); err != nil {
		return err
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
