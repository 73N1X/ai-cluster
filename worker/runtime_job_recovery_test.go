package main

import (
	"ai-cluster/protocol"
	"strings"
	"testing"
	"time"
)

func TestRuntimeJobJournalRecovery(t *testing.T) {
	directory := t.TempDir()

	nodeID := strings.Repeat("a", 32)

	now := time.Now().UTC()

	job := protocol.Job{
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

	journal := jobJournal{
		Job: job,
	}

	if err := saveJobJournal(
		directory, journal,
	); err != nil {
		t.Fatal(err)
	}

	recovered, err := loadJobJournal(
		directory, job.ID,
	)

	if err != nil {
		t.Fatal(err)
	}

	if recovered.Job.RuntimeID != job.RuntimeID ||
		recovered.Job.CatalogSequence != job.CatalogSequence ||
		recovered.Result != nil ||
		!recovered.Job.ExpiresAt.Equal(job.ExpiresAt) {
		t.Fatal("Invalid recovered runtime job")
	}

	if !validRemoteJob(recovered.Job, nodeID) {
		t.Fatal("Recovered runtime job rejected")
	}

	journal.Result = &protocol.JobResult{
		JobID:  job.ID,
		Status: protocol.JobCompleted,

		Runtime: &protocol.RuntimeProvisionResult{
			RuntimeID:       job.RuntimeID,
			CatalogSequence: job.CatalogSequence,
			Installed:       true,
			Ready:           true,
			Devices: []string{
				"CUDA0: NVIDIA GeForce RTX 5070 Ti",
			},
			DurationMS: 120000,
		},
	}

	if err := saveJobJournal(
		directory, journal,
	); err != nil {
		t.Fatal(err)
	}

	recovered, err = loadJobJournal(
		directory, job.ID,
	)

	if err != nil {
		t.Fatal(err)
	}

	if recovered.Result == nil ||
		recovered.Result.Runtime == nil ||
		!recovered.Result.Runtime.Ready ||
		recovered.Result.Status != protocol.JobCompleted {
		t.Fatal("Terminal runtime result not persisted")
	}

	t.Log("Unfinished runtime job recovered")
	t.Log("Authorized catalog sequence preserved")
	t.Log("Terminal runtime result persisted")
}
