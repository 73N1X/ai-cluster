package protocol

import (
	"math"
	"strings"
	"testing"
)

func TestInferenceRequestValidation(t *testing.T) {
	valid := InferenceRequest{
		Prompt:        "Write a Go function that adds two integers.",
		ContextTokens: 2048,
		MaxTokens:     128,
		Temperature:   0.2,
	}

	if err := ValidateInferenceRequest(&valid); err != nil {
		t.Fatal(err)
	}

	cases := map[string]func(*InferenceRequest){

		"empty prompt": func(r *InferenceRequest) {
			r.Prompt = " "
		},

		"oversized prompt": func(r *InferenceRequest) {
			r.Prompt = strings.Repeat("a", MaxInferencePromptBytes+1)
		},

		"invalid context": func(r *InferenceRequest) {
			r.ContextTokens = 0
		},

		"excessive output": func(r *InferenceRequest) {
			r.MaxTokens = MaxInferenceTokens + 1
		},

		"negative temperature": func(r *InferenceRequest) {
			r.Temperature = -1
		},

		"nonfinite temperature": func(r *InferenceRequest) {
			r.Temperature = math.NaN()
		},
	}

	for name, modify := range cases {
		t.Run(name, func(t *testing.T) {
			request := valid

			modify(&request)

			if err := ValidateInferenceRequest(
				&request,
			); err == nil {
				t.Fatal("Invalid inference request accepted")
			}
		})
	}
}
