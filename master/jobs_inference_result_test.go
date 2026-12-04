package main

import (
	"ai-cluster/protocol"
	"math"
	"strings"
	"testing"
	"time"
)

func TestInferenceJobResultValidation(t *testing.T) {
	now := time.Now().UTC()

	job := protocol.Job{
		ID:        strings.Repeat("a", 64),
		Type:      protocol.JobInference,
		ModelID:   "test-coder",
		CreatedAt: now,
		ExpiresAt: now.Add(12 * time.Minute),
		Inference: &protocol.InferenceRequest{
			Prompt:        "Write a Go function.",
			ContextTokens: 2048,
			MaxTokens:     128,
			Temperature:   0.2,
		},
	}

	valid := protocol.JobResult{
		JobID:  job.ID,
		Status: protocol.JobCompleted,
		Inference: &protocol.InferenceResult{
			ModelID:               job.ModelID,
			RuntimeID:             "test-runtime",
			Text:                  "func Add(a, b int) int { return a+b }",
			ContextTokens:         2048,
			PromptTokens:          20,
			GeneratedTokens:       16,
			StartupMS:             2000,
			GenerationMS:          200,
			DurationMS:            2500,
			PromptTokensPerSecond: 1000,
			TokensPerSecond:       80,
			FinishReason:          "stop",
		},
	}

	if err := validateInferenceJobResult(&job, &valid); err != nil {
		t.Fatal(err)
	}

	cases := map[string]func(*protocol.JobResult){
		"wrong model": func(r *protocol.JobResult) {
			r.Inference.ModelID = "wrong"
		},
		"missing output": func(r *protocol.JobResult) {
			r.Inference = nil
		},
		"wrong context": func(r *protocol.JobResult) {
			r.Inference.ContextTokens = 8192
		},
		"excessive tokens": func(r *protocol.JobResult) {
			r.Inference.GeneratedTokens = 129
		},
		"empty response": func(r *protocol.JobResult) {
			r.Inference.Text = ""
		},
		"oversized response": func(r *protocol.JobResult) {
			r.Inference.Text = strings.Repeat("a", protocol.MaxInferenceOutputBytes+1)
		},
		"invalid metrics": func(r *protocol.JobResult) {
			r.Inference.TokensPerSecond = math.NaN()
		},
		"negative duration": func(r *protocol.JobResult) {
			r.Inference.GenerationMS = -1
		},
		"invalid finish reason": func(r *protocol.JobResult) {
			r.Inference.FinishReason = "unknown"
		},
		"unexpected result type": func(r *protocol.JobResult) {
			r.Model = &protocol.ModelProvisionResult{}
		},
		"unexpected error": func(r *protocol.JobResult) {
			r.Error = "failure"
		},
		"invalid running result": func(r *protocol.JobResult) {
			r.Status = protocol.JobRunning
		},
	}

	for name, modify := range cases {
		t.Run(name, func(t *testing.T) {
			result := valid
			output := *valid.Inference
			result.Inference = &output

			modify(&result)

			if err := validateInferenceJobResult(&job, &result); err == nil {
				t.Fatal("Invalid inference result accepted")
			}
		})
	}

	running := protocol.JobResult{
		JobID:  job.ID,
		Status: protocol.JobRunning,
	}

	if err := validateInferenceJobResult(&job, &running); err != nil {
		t.Fatal(err)
	}

	failed := protocol.JobResult{
		JobID:  job.ID,
		Status: protocol.JobFailed,
		Error:  "Insufficient free VRAM",
	}

	if err := validateInferenceJobResult(&job, &failed); err != nil {
		t.Fatal(err)
	}

	t.Log("Inference result validation verified")
}
