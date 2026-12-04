package main

import (
	"ai-cluster/protocol"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestInferenceJournalPersistence(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().UTC()

	workerID := strings.Repeat("a", 32)

	journal := jobJournal{
		Job: protocol.Job{
			ID:              strings.Repeat("b", 64),
			Type:            protocol.JobInference,
			Status:          protocol.JobDispatched,
			WorkerID:        workerID,
			TargetNodeID:    workerID,
			ModelID:         "test-coder",
			CatalogSequence: 1,
			CreatedAt:       now,
			ExpiresAt:       now.Add(12 * time.Minute),

			Inference: &protocol.InferenceRequest{
				Prompt: strings.Repeat(
					"<",
					protocol.MaxInferencePromptBytes,
				),
				ContextTokens: 2048,
				MaxTokens:     128,
				Temperature:   0.2,
			},
		},
	}

	journal.Result = &protocol.JobResult{
		JobID:  journal.Job.ID,
		Status: protocol.JobCompleted,

		Inference: &protocol.InferenceResult{
			ModelID:   journal.Job.ModelID,
			RuntimeID: "test-runtime",

			Text: strings.Repeat(
				">",
				protocol.MaxInferenceOutputBytes,
			),

			ContextTokens:   2048,
			PromptTokens:    20,
			GeneratedTokens: 128,
			DurationMS:      2000,
			GenerationMS:    1000,
			TokensPerSecond: 128,
			FinishReason:    "length",
		},
	}

	if err := saveJobJournal(dir, journal); err != nil {
		t.Fatal(err)
	}

	path := jobJournalPath(dir, journal.Job.ID)

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	if info.Size() <= 32768 {
		t.Fatal("Test did not exceed previous journal limit")
	}

	loaded, err := loadJobJournal(dir, journal.Job.ID)
	if err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(loaded, &journal) {
		t.Fatal("Inference journal mismatch")
	}

	t.Log("Large inference journal verified:", info.Size(), "bytes")
}

func TestOversizedInferenceJournalRejected(t *testing.T) {
	dir := t.TempDir()
	id := strings.Repeat("a", 64)

	journal := jobJournal{
		Job: protocol.Job{
			ID: id,
			Inference: &protocol.InferenceRequest{
				Prompt: strings.Repeat(
					"a", maxJobJournalBytes+1,
				),
			},
		},
	}

	if err := saveJobJournal(dir, journal); err == nil {
		t.Fatal("Oversized journal write accepted")
	}

	path := jobJournalPath(dir, id)

	if err := os.WriteFile(
		path,
		make([]byte, maxJobJournalBytes+1),
		0600,
	); err != nil {
		t.Fatal(err)
	}

	if _, err := loadJobJournal(dir, id); err == nil {
		t.Fatal("Oversized journal read accepted")
	}

	t.Log("Journal read and write limits enforced")
}
