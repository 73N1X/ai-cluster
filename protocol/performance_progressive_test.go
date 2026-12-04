package protocol

import (
	"reflect"
	"strings"
	"testing"
)

func TestProgressivePerformanceWorkloads(t *testing.T) {

	previousContext := 0
	previousBytes := 0

	uuid := "GPU-12345678-1234-1234-1234-123456789abc"

	for _, workload := range PerformanceWorkloads() {

		t.Run(workload.Profile, func(t *testing.T) {

			request, ok := PerformanceBenchmarkRequest(
				workload.Profile,
				uuid,
				"generic-runtime",
				13000,
			)

			if !ok || request == nil {
				t.Fatal("benchmark construction failed")
			}

			if request.ContextTokens != workload.ContextTokens ||
				request.MaxTokens != workload.MaxTokens {

				t.Fatal("unexpected workload configuration")
			}

			if request.ContextTokens <= previousContext ||
				len(request.Prompt) <= previousBytes {

				t.Fatal("workload is not progressive")
			}

			if !ValidPerformanceBenchmark(request) {
				t.Fatal("canonical benchmark rejected")
			}

			if err := ValidateInferenceRequest(request); err != nil {
				t.Fatalf("invalid benchmark request: %v", err)
			}

			repeated, ok := PerformanceBenchmarkRequest(
				workload.Profile,
				uuid,
				"generic-runtime",
				13000,
			)

			if !ok || !reflect.DeepEqual(request, repeated) {
				t.Fatal("non-deterministic benchmark")
			}

			previousContext = request.ContextTokens
			previousBytes = len(request.Prompt)

			modified := *request
			modified.Prompt += " modified"

			if ValidPerformanceBenchmark(&modified) {
				t.Fatal("modified benchmark accepted")
			}

			modified = *request
			modified.ContextTokens *= 2

			if ValidPerformanceBenchmark(&modified) {
				t.Fatal("modified context accepted")
			}

			modified = *request
			modified.MaxTokens++

			if ValidPerformanceBenchmark(&modified) {
				t.Fatal("modified output budget accepted")
			}

			t.Logf(
				"context=%d prompt_bytes=%d output_tokens=%d",
				request.ContextTokens,
				len(request.Prompt),
				request.MaxTokens,
			)
		})
	}
}

func TestProgressivePerformanceUnknownProfile(t *testing.T) {

	if _, ok := FindPerformanceWorkload(
		"unknown-profile",
	); ok {
		t.Fatal("unknown workload accepted")
	}

	if _, ok := PerformanceBenchmarkRequest(
		"unknown-profile",
		"GPU-12345678-1234-1234-1234-123456789abc",
		"generic-runtime",
		13000,
	); ok {
		t.Fatal("unknown benchmark accepted")
	}
}

func TestProgressivePerformanceVulkan(t *testing.T) {

	for _, workload := range PerformanceWorkloads() {

		t.Run(workload.Profile, func(t *testing.T) {

			request, ok := PerformanceVulkanBenchmarkRequest(
				workload.Profile,
				"GPU-12345678-1234-1234-1234-123456789abc",
				"generic-vulkan-runtime",
				4211003,
				strings.Repeat("a", 32),
				12345,
			)

			if !ok || request == nil {
				t.Fatal("Vulkan benchmark construction failed")
			}

			if !ValidPerformanceBenchmark(request) {
				t.Fatal("Vulkan benchmark rejected")
			}

			if err := ValidateInferenceRequest(request); err != nil {
				t.Fatal(err)
			}

			if request.ContextTokens != workload.ContextTokens {
				t.Fatal("unexpected Vulkan benchmark context")
			}
		})
	}
}
