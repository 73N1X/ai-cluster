package main

import (
	"ai-cluster/protocol"
	"strings"
	"testing"
	"time"
)

func TestModelRemoteJobValidation(t *testing.T) {
	nodeID := strings.Repeat("a", 32)

	now := time.Now().UTC()

	valid := protocol.Job{
		ID:     strings.Repeat("b", 64),
		Type:   protocol.JobModelProvision,
		Status: protocol.JobDispatched,

		WorkerID:     nodeID,
		TargetNodeID: nodeID,

		ModelID:         "qwen2.5-coder-7b-instruct-q4_k_m",
		CatalogSequence: 1,

		CreatedAt: now,
		ExpiresAt: now.Add(12 * time.Hour),
	}

	if !validRemoteJob(valid, nodeID) {
		t.Fatal("Valid model job rejected")
	}

	cases := map[string]func(*protocol.Job){

		"unauthorized target": func(j *protocol.Job) {
			j.TargetNodeID = strings.Repeat("c", 32)
		},

		"unsafe model ID": func(j *protocol.Job) {
			j.ModelID = "../../model"
		},

		"reserved filename": func(j *protocol.Job) {
			j.ModelID = "con"
		},

		"missing catalog sequence": func(j *protocol.Job) {
			j.CatalogSequence = 0
		},

		"unexpected runtime ID": func(j *protocol.Job) {
			j.RuntimeID = "llama-runtime"
		},

		"expired job": func(j *protocol.Job) {
			j.ExpiresAt = now.Add(-time.Minute)
		},

		"excessive deadline": func(j *protocol.Job) {
			j.ExpiresAt = now.Add(24 * time.Hour)
		},

		"wrong worker": func(j *protocol.Job) {
			j.WorkerID = strings.Repeat("d", 32)
		},
	}

	for name, modify := range cases {
		t.Run(name, func(t *testing.T) {
			job := valid

			modify(&job)

			if validRemoteJob(job, nodeID) {
				t.Fatal("Invalid model job accepted")
			}
		})
	}

	t.Log("Model remote job authorization validated")
}
