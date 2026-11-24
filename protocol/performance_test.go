package protocol

import "testing"

func TestPerformanceBenchmarkValidation(t *testing.T) {
	const uuid = "GPU-11111111-1111-1111-1111-111111111111"

	request, ok := PerformanceBenchmarkRequest(
		PerformanceBasicV1,
		uuid,
		"test-runtime",
		13040,
	)

	if !ok || ValidateInferenceRequest(request) != nil {
		t.Fatal("Valid benchmark rejected")
	}

	cases := map[string]func(*InferenceRequest){
		"Modified prompt": func(r *InferenceRequest) {
			r.Prompt += " modified"
		},
		"Modified context": func(r *InferenceRequest) {
			r.ContextTokens = 2048
		},
		"Modified generation": func(r *InferenceRequest) {
			r.MaxTokens = 128
		},
		"Modified temperature": func(r *InferenceRequest) {
			r.Temperature = 0.5
		},
		"Invalid GPU": func(r *InferenceRequest) {
			r.GPUUUID = "invalid"
		},
		"Missing runtime": func(r *InferenceRequest) {
			r.BenchmarkRuntimeID = ""
		},
		"Missing driver": func(r *InferenceRequest) {
			r.BenchmarkDriverAPI = 0
		},
		"Unknown profile": func(r *InferenceRequest) {
			r.BenchmarkProfile = "unknown-v1"
		},
		"Incomplete benchmark": func(r *InferenceRequest) {
			r.BenchmarkProfile = ""
		},
	}

	for name, modify := range cases {
		t.Run(name, func(t *testing.T) {
			invalid := *request
			modify(&invalid)

			if ValidateInferenceRequest(&invalid) == nil {
				t.Fatal("Invalid benchmark accepted")
			}
		})
	}
}
