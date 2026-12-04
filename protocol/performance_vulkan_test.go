package protocol

import "testing"

func TestVulkanPerformanceBenchmark(t *testing.T) {

	const uuid = "GPU-11111111-1111-1111-1111-111111111111"
	const runtime = "llama-b12674-vulkan-win-amd64"
	const driver = "7bae5eb392a1529290f25ac28b6be181"

	request, ok := PerformanceVulkanBenchmarkRequest(
		PerformanceBasicV1,
		uuid,
		runtime,
		VulkanAPIVersion12,
		driver,
		123456,
	)

	if !ok || request == nil {
		t.Fatal("Vulkan benchmark construction failed")
	}

	if err := ValidateInferenceRequest(request); err != nil {
		t.Fatal("Valid Vulkan benchmark rejected:", err)
	}

	cuda, ok := PerformanceBenchmarkRequest(
		PerformanceBasicV1,
		uuid,
		"llama-b12674-cuda12.4-win-amd64",
		13040,
	)

	if !ok {
		t.Fatal("CUDA benchmark construction failed")
	}

	if request.Prompt != cuda.Prompt ||
		request.ContextTokens != cuda.ContextTokens ||
		request.MaxTokens != cuda.MaxTokens ||
		request.Temperature != cuda.Temperature {

		t.Fatal("Backend benchmark workloads differ")
	}

	cases := map[string]func(*InferenceRequest){

		"Modified prompt": func(r *InferenceRequest) {
			r.Prompt += " modified"
		},

		"Modified context": func(r *InferenceRequest) {
			r.ContextTokens = 2048
		},

		"Missing driver UUID": func(r *InferenceRequest) {
			r.BenchmarkVulkanDriverUUID = ""
		},

		"Invalid driver UUID": func(r *InferenceRequest) {
			r.BenchmarkVulkanDriverUUID = "invalid"
		},

		"Zero driver UUID": func(r *InferenceRequest) {
			r.BenchmarkVulkanDriverUUID =
				"00000000000000000000000000000000"
		},

		"Runtime mismatch": func(r *InferenceRequest) {
			r.RuntimeID = "different-runtime"
		},

		"Missing API version": func(r *InferenceRequest) {
			r.BenchmarkDriverAPI = 0
		},

		"Missing benchmark profile": func(r *InferenceRequest) {
			r.BenchmarkProfile = ""
		},

		"Modified generation length": func(r *InferenceRequest) {
			r.MaxTokens = 128
		},

		"Modified temperature": func(r *InferenceRequest) {
			r.Temperature = 0.5
		},

		"Incorrect backend": func(r *InferenceRequest) {
			r.Backend = "CUDA"
		},
	}

	for name, modify := range cases {

		t.Run(name, func(t *testing.T) {

			candidate := *request
			modify(&candidate)

			if ValidateInferenceRequest(&candidate) == nil {
				t.Fatal("Invalid Vulkan benchmark accepted")
			}
		})
	}
}
