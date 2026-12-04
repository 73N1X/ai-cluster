package main

import (
	"ai-cluster/protocol"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const maxJobJournalBytes = protocol.MaxInferenceJobJSONBytes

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

	if len(data) > maxJobJournalBytes {
		return fmt.Errorf("job journal too large")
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

	path := jobJournalPath(dir, id)

	info, err := os.Lstat(path)

	if err != nil {
		return nil, err
	}

	if !info.Mode().IsRegular() ||
		info.Size() <= 0 ||
		info.Size() > maxJobJournalBytes {
		return nil, fmt.Errorf("invalid job journal file")
	}

	file, err := os.Open(path)

	if err != nil {
		return nil, err
	}

	defer file.Close()

	data, err := io.ReadAll(
		io.LimitReader(file, maxJobJournalBytes+1),
	)
	if err != nil {
		return nil, err
	}

	if len(data) > maxJobJournalBytes {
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
