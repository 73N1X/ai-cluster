package protocol

import "testing"

func TestExplicitInferenceBackend(t *testing.T) {

	valid := InferenceRequest{
		RuntimeID: "llama-b12674-vulkan-win-amd64",
		Backend:   "Vulkan",

		GPUUUID: "GPU-11111111-2222-3333-4444-555555555555",

		Prompt:        "Write a Go hello world program.",
		ContextTokens: 1024,
		MaxTokens:     128,
		Temperature:   0,
	}

	if err := ValidateInferenceRequest(&valid); err != nil {
		t.Fatal(err)
	}

	cases := map[string]func(*InferenceRequest){

		"Unsupported backend": func(r *InferenceRequest) {
			r.Backend = "Unknown"
		},

		"Missing runtime": func(r *InferenceRequest) {
			r.RuntimeID = ""
		},

		"Missing backend": func(r *InferenceRequest) {
			r.Backend = ""
		},

		"Missing UUID": func(r *InferenceRequest) {
			r.GPUUUID = ""
		},

		"Invalid runtime path": func(r *InferenceRequest) {
			r.RuntimeID = "../../llama-server.exe"
		},

		"Unsupported benchmark": func(r *InferenceRequest) {
			r.BenchmarkProfile = "basic-v1"
		},
	}

	for name, modify := range cases {

		t.Run(name, func(t *testing.T) {

			request := valid

			modify(&request)

			if err := ValidateInferenceRequest(
				&request,
			); err == nil {

				t.Fatal("Invalid backend request accepted")
			}
		})
	}
}

func TestLegacyInferenceBackendCompatibility(t *testing.T) {

	request := InferenceRequest{
		Prompt:        "Write a Go function.",
		ContextTokens: 1024,
		MaxTokens:     128,
		Temperature:   0,
	}

	if err := ValidateInferenceRequest(
		&request,
	); err != nil {

		t.Fatal(err)
	}
}
