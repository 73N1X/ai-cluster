package main

import (
	"ai-cluster/protocol"
	"strings"
	"testing"
	"time"
)

func TestRemoteInferenceJobAuthorization(t *testing.T) {
	nodeID := strings.Repeat("a", 32)

	now := time.Now().UTC()

	valid := protocol.Job{
		ID: strings.Repeat("b", 64),

		Type:   protocol.JobInference,
		Status: protocol.JobDispatched,

		WorkerID:     nodeID,
		TargetNodeID: nodeID,

		ModelID:         "qwen2.5-coder-7b-instruct-q4_k_m",
		CatalogSequence: 1,

		CreatedAt: now,
		ExpiresAt: now.Add(12 * time.Minute),

		Inference: &protocol.InferenceRequest{
			Prompt:        "Write a Go function.",
			ContextTokens: 2048,
			MaxTokens:     128,
			Temperature:   0.2,
		},
	}

	if !validRemoteJob(valid, nodeID) {
		t.Fatal("Valid inference job rejected")
	}

	cases := map[string]func(*protocol.Job){

		"wrong worker": func(j *protocol.Job) {
			j.WorkerID = strings.Repeat("c", 32)
		},

		"wrong target": func(j *protocol.Job) {
			j.TargetNodeID = strings.Repeat("c", 32)
		},

		"missing request": func(j *protocol.Job) {
			j.Inference = nil
		},

		"invalid model": func(j *protocol.Job) {
			j.ModelID = "../../model"
		},

		"unauthorized runtime": func(j *protocol.Job) {
			j.RuntimeID = "external-runtime"
		},

		"missing catalog": func(j *protocol.Job) {
			j.CatalogSequence = 0
		},

		"expired job": func(j *protocol.Job) {
			j.ExpiresAt = now.Add(-time.Second)
		},

		"excessive lifetime": func(j *protocol.Job) {
			j.ExpiresAt = now.Add(time.Hour)
		},

		"invalid generation limit": func(j *protocol.Job) {
			j.Inference.MaxTokens = 100000
		},

		"unexpected job status": func(j *protocol.Job) {
			j.Status = protocol.JobQueued
		},

		"unexpected inference payload": func(j *protocol.Job) {
			j.Type = protocol.JobModelProvision
		},
	}

	for name, modify := range cases {
		t.Run(name, func(t *testing.T) {
			job := valid

			request := *valid.Inference

			job.Inference = &request

			modify(&job)

			if validRemoteJob(job, nodeID) {
				t.Fatal(
					"Unauthorized inference job accepted",
				)
			}
		})
	}

	t.Log("Remote inference authorization verified")
}
