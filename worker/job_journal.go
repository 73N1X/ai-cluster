package main

import (
	"ai-cluster/protocol"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

type jobJournal struct {
	Job    protocol.Job        `json:"job"`
	Result *protocol.JobResult `json:"result,omitempty"`
}

func jobStorageDir(dir, master, nodeID string) string {
	digest := sha256.Sum256([]byte(master + "\n" + nodeID))

	return filepath.Join(
		dir, "jobs", fmt.Sprintf("%x", digest),
	)
}

func jobJournalPath(dir, id string) string {
	return filepath.Join(dir, id+".json")
}

func saveJobJournal(dir string, journal jobJournal) error {
	if !validSecret(journal.Job.ID) {
		return fmt.Errorf("invalid job identity")
	}

	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}

	data, err := json.Marshal(journal)
	if err != nil {
		return err
	}

	file, err := os.CreateTemp(dir, ".job-*.tmp")
	if err != nil {
		return err
	}

	defer os.Remove(file.Name())
	defer file.Close()

	if _, err := file.Write(data); err != nil {
		return err
	}

	if err := file.Sync(); err != nil {
		return err
	}

	if err := file.Close(); err != nil {
		return err
	}

	return replaceRuntimeCatalogState(
		file.Name(),
		jobJournalPath(dir, journal.Job.ID),
	)
}

func loadJobJournal(dir, id string) (*jobJournal, error) {
	if !validSecret(id) {
		return nil, fmt.Errorf("invalid job identity")
	}

	data, err := os.ReadFile(jobJournalPath(dir, id))
	if err != nil {
		return nil, err
	}

	if len(data) > 32768 {
		return nil, fmt.Errorf("job journal too large")
	}

	var journal jobJournal

	if err := json.Unmarshal(data, &journal); err != nil {
		return nil, err
	}

	if journal.Job.ID != id {
		return nil, fmt.Errorf("job journal identity mismatch")
	}

	if journal.Result != nil &&
		journal.Result.JobID != id {
		return nil, fmt.Errorf("job result identity mismatch")
	}

	return &journal, nil
}
