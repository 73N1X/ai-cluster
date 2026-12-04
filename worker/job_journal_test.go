package main

import (
	"ai-cluster/protocol"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestJobJournalPersistence(t *testing.T) {
	dir := t.TempDir()

	job := protocol.Job{
		ID:           strings.Repeat("a", 64),
		Type:         protocol.JobBenchmark,
		Status:       protocol.JobDispatched,
		WorkerID:     strings.Repeat("b", 32),
		TargetNodeID: strings.Repeat("c", 32),
		CreatedAt:    time.Now().UTC(),
		ExpiresAt:    time.Now().UTC().Add(5 * time.Minute),
	}

	journal := jobJournal{Job: job}

	if err := saveJobJournal(dir, journal); err != nil {
		t.Fatal(err)
	}

	loaded, err := loadJobJournal(dir, job.ID)

	if err != nil {
		t.Fatal(err)
	}

	if loaded.Job.ID != job.ID ||
		loaded.Result != nil {
		t.Fatal("Invalid persisted job")
	}

	journal.Result = &protocol.JobResult{
		JobID:  job.ID,
		Status: protocol.JobFailed,
		Error:  "test timeout",
	}

	if err := saveJobJournal(dir, journal); err != nil {
		t.Fatal(err)
	}

	loaded, err = loadJobJournal(dir, job.ID)

	if err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(
		loaded.Result, journal.Result,
	) {
		t.Fatal("Persisted job result mismatch")
	}
}

func TestRemoteJobValidation(t *testing.T) {
	id := strings.Repeat("b", 32)

	job := protocol.Job{
		ID:           strings.Repeat("a", 64),
		Type:         protocol.JobBenchmark,
		Status:       protocol.JobDispatched,
		WorkerID:     id,
		TargetNodeID: strings.Repeat("c", 32),
		ExpiresAt:    time.Now().Add(5 * time.Minute),
	}

	if !validRemoteJob(job, id) {
		t.Fatal("Valid job rejected")
	}

	if validRemoteJob(job, strings.Repeat("d", 32)) {
		t.Fatal("Foreign job accepted")
	}

	invalid := job
	invalid.Type = protocol.JobType("shell")

	if validRemoteJob(invalid, id) {
		t.Fatal("Unsupported job type accepted")
	}

	invalid = job
	invalid.TargetNodeID = id

	if validRemoteJob(invalid, id) {
		t.Fatal("Self benchmark accepted")
	}

	invalid = job
	invalid.ExpiresAt = time.Now().Add(-time.Minute)

	if validRemoteJob(invalid, id) {
		t.Fatal("Expired job accepted")
	}

	invalid = job
	invalid.ID = "../../invalid"

	if validRemoteJob(invalid, id) {
		t.Fatal("Invalid job identity accepted")
	}
}
