package main

import (
	"ai-cluster/protocol"
	"strings"
	"testing"
	"time"
)

func TestRuntimeRemoteJobAuthorization(t *testing.T) {
	nodeID := strings.Repeat("a", 32)

	now := time.Now().UTC()

	valid := protocol.Job{
		ID:              strings.Repeat("b", 64),
		Type:            protocol.JobRuntimeProvision,
		Status:          protocol.JobDispatched,
		WorkerID:        nodeID,
		TargetNodeID:    nodeID,
		RuntimeID:       "llama-b12674-cuda13.5-win-amd64",
		CatalogSequence: 1,
		CreatedAt:       now,
		ExpiresAt:       now.Add(2 * time.Hour),
	}

	if !validRemoteJob(valid, nodeID) {
		t.Fatal("Valid runtime job rejected")
	}

	cases := map[string]func(*protocol.Job){

		"foreign worker": func(job *protocol.Job) {
			job.WorkerID = strings.Repeat("c", 32)
		},

		"foreign target": func(job *protocol.Job) {
			job.TargetNodeID = strings.Repeat("c", 32)
		},

		"invalid runtime path": func(job *protocol.Job) {
			job.RuntimeID = "../invalid"
		},

		"missing catalog sequence": func(job *protocol.Job) {
			job.CatalogSequence = 0
		},

		"expired job": func(job *protocol.Job) {
			job.ExpiresAt = now.Add(-time.Minute)
		},

		"excessive deadline": func(job *protocol.Job) {
			job.ExpiresAt = now.Add(24 * time.Hour)
		},

		"queued job": func(job *protocol.Job) {
			job.Status = protocol.JobQueued
		},

		"unknown job type": func(job *protocol.Job) {
			job.Type = protocol.JobType("arbitrary_command")
		},
	}

	for name, modify := range cases {
		t.Run(name, func(t *testing.T) {
			job := valid

			modify(&job)

			if validRemoteJob(job, nodeID) {
				t.Fatal("Unauthorized job accepted")
			}
		})
	}
}
