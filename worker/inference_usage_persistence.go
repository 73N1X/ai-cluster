package main

import (
	"ai-cluster/ipc"

	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	usagePersistenceVersion = 1
	usagePersistenceLimit   = 16384
	usageFlushInterval      = 5 * time.Second

	// Preserve exact integer representation in Desktop.
	usageMaxSafeInteger = uint64(1<<53 - 1)
)

type usageDiskState struct {
	Version int                      `json:"version"`
	SavedAt time.Time                `json:"saved_at"`
	Totals  ipc.InferenceUsageTotals `json:"totals"`
}

type usagePersistence struct {
	saveMu sync.Mutex

	path   string
	status string

	base ipc.InferenceUsageTotals

	savedAt          time.Time
	savedCompletions uint64
}

func validUsageTotals(
	totals ipc.InferenceUsageTotals,
) bool {

	if totals.StartedAt.IsZero() ||
		totals.RuntimeCompletions > usageMaxSafeInteger ||
		totals.RuntimeDurationMS > usageMaxSafeInteger ||
		totals.InputTokens > usageMaxSafeInteger ||
		totals.OutputTokens > usageMaxSafeInteger ||
		totals.TotalTokens > usageMaxSafeInteger {

		return false
	}

	if totals.InputTokens > usageMaxSafeInteger-totals.OutputTokens ||
		totals.TotalTokens != totals.InputTokens+totals.OutputTokens {

		return false
	}

	if totals.RuntimeCompletions == 0 {

		return totals.TotalTokens == 0 &&
			totals.RuntimeDurationMS == 0
	}

	return totals.InputTokens >= totals.RuntimeCompletions &&
		totals.OutputTokens >= totals.RuntimeCompletions
}

func readUsageState(
	path string,
) (usageDiskState, error) {

	var state usageDiskState

	info, err := os.Lstat(path)

	if err != nil {
		return state, err
	}

	if !info.Mode().IsRegular() ||
		info.Size() <= 0 ||
		info.Size() > usagePersistenceLimit {

		return state, fmt.Errorf(
			"invalid inference usage file",
		)
	}

	file, err := os.Open(path)

	if err != nil {
		return state, err
	}

	defer file.Close()

	raw, err := io.ReadAll(
		io.LimitReader(
			file,
			usagePersistenceLimit+1,
		),
	)

	if err != nil {
		return state, err
	}

	if len(raw) > usagePersistenceLimit {

		return state, fmt.Errorf(
			"inference usage file too large",
		)
	}

	if err := json.Unmarshal(raw, &state); err != nil {
		return state, err
	}

	if state.Version != usagePersistenceVersion ||
		state.SavedAt.IsZero() ||
		state.SavedAt.Before(state.Totals.StartedAt) ||
		!validUsageTotals(state.Totals) {

		return state, fmt.Errorf(
			"invalid inference usage state",
		)
	}

	return state, nil
}

func writeUsageState(
	path string,
	state usageDiskState,
) error {

	if state.Version != usagePersistenceVersion ||
		state.SavedAt.IsZero() ||
		state.SavedAt.Before(state.Totals.StartedAt) ||
		!validUsageTotals(state.Totals) {

		return fmt.Errorf(
			"invalid inference usage totals",
		)
	}

	data, err := json.Marshal(state)

	if err != nil {
		return err
	}

	if len(data) > usagePersistenceLimit {

		return fmt.Errorf(
			"inference usage state too large",
		)
	}

	dir := filepath.Dir(path)

	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}

	file, err := os.CreateTemp(
		dir,
		".inference-usage-*.tmp",
	)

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

	// Reuse the existing Worker replacement helper.
	return replaceRuntimeCatalogState(
		file.Name(),
		path,
	)
}

func (l *inferenceUsageLedger) configurePersistence(
	path string,
) error {

	l.mu.Lock()
	defer l.mu.Unlock()

	if path == "" ||
		l.completions != 0 ||
		l.persistence.status != "" {

		return fmt.Errorf(
			"inference usage already initialized",
		)
	}

	state, err := readUsageState(path)

	if err != nil && !os.IsNotExist(err) {

		// Never overwrite an unreadable or invalid ledger.
		l.persistence.status = "read_error"

		return err
	}

	l.persistence.path = path

	l.persistence.base = ipc.InferenceUsageTotals{
		StartedAt: l.startedAt,
	}

	l.persistence.status = "ready"

	if err == nil {

		l.persistence.base = state.Totals
		l.persistence.savedAt = state.SavedAt

		l.persistence.savedCompletions =
			state.Totals.RuntimeCompletions
	}

	return nil
}

func (l *inferenceUsageLedger) lifetimeLocked() (
	ipc.InferenceUsageTotals,
	bool,
) {

	var totals ipc.InferenceUsageTotals

	if l.persistence.path == "" {
		return totals, false
	}

	totals = l.persistence.base

	for _, pair := range []struct {
		target *uint64
		value  uint64
	}{
		{&totals.RuntimeCompletions, l.completions},
		{&totals.InputTokens, l.inputTokens},
		{&totals.OutputTokens, l.outputTokens},
		{&totals.RuntimeDurationMS, l.durationMS},
	} {

		if *pair.target > usageMaxSafeInteger ||
			pair.value > usageMaxSafeInteger-*pair.target {

			return ipc.InferenceUsageTotals{}, false
		}

		*pair.target += pair.value
	}

	if totals.InputTokens >
		usageMaxSafeInteger-totals.OutputTokens {

		return ipc.InferenceUsageTotals{}, false
	}

	totals.TotalTokens =
		totals.InputTokens + totals.OutputTokens

	return totals, validUsageTotals(totals)
}

func (l *inferenceUsageLedger) attachPersistenceLocked(
	snapshot *ipc.InferenceUsageSnapshot,
) {

	status := l.persistence.status

	if status == "" {
		status = "session_only"
	}

	totals, valid := l.lifetimeLocked()

	if valid {

		snapshot.Lifetime = &totals

		if status == "ready" &&
			totals.RuntimeCompletions !=
				l.persistence.savedCompletions {

			status = "pending"
		}

	} else if l.persistence.path != "" {

		status = "invalid_totals"
	}

	snapshot.PersistenceStatus = status

	if !l.persistence.savedAt.IsZero() {

		savedAt := l.persistence.savedAt

		snapshot.LastSavedAt = &savedAt
	}
}

func (l *inferenceUsageLedger) flushPersistence() error {

	// Only one disk writer. Inference accounting uses
	// the separate ledger mutex and never waits for I/O.
	l.persistence.saveMu.Lock()
	defer l.persistence.saveMu.Unlock()

	l.mu.RLock()

	path := l.persistence.path
	totals, valid := l.lifetimeLocked()
	saved := l.persistence.savedCompletions

	l.mu.RUnlock()

	if path == "" {
		return nil
	}

	if !valid {

		return fmt.Errorf(
			"inference usage totals exceed valid limits",
		)
	}

	if totals.RuntimeCompletions == saved {
		return nil
	}

	state := usageDiskState{
		Version: usagePersistenceVersion,
		SavedAt: time.Now().UTC(),
		Totals:  totals,
	}

	err := writeUsageState(path, state)

	l.mu.Lock()
	defer l.mu.Unlock()

	if err != nil {

		l.persistence.status = "write_error"

		return err
	}

	l.persistence.savedCompletions =
		totals.RuntimeCompletions

	l.persistence.savedAt = state.SavedAt
	l.persistence.status = "ready"

	return nil
}

func inferenceUsageStoragePath(
	dir string,
	master string,
) (string, error) {

	if dir == "" || master == "" {

		return "", fmt.Errorf(
			"missing Worker usage identity",
		)
	}

	nodePath := filepath.Join(dir, "node.id")

	info, err := os.Lstat(nodePath)

	if err != nil {
		return "", err
	}

	if !info.Mode().IsRegular() ||
		info.Size() <= 0 ||
		info.Size() > 128 {

		return "", fmt.Errorf(
			"invalid Worker node identity file",
		)
	}

	raw, err := os.ReadFile(nodePath)

	if err != nil {
		return "", err
	}

	if len(raw) > 128 {

		return "", fmt.Errorf(
			"oversized Worker node identity",
		)
	}

	nodeID := strings.TrimSpace(string(raw))

	decoded, err := hex.DecodeString(nodeID)

	if err != nil || len(decoded) != 16 {

		return "", fmt.Errorf(
			"invalid Worker node identity",
		)
	}

	digest := sha256.Sum256(
		[]byte(master + "\n" + nodeID),
	)

	return filepath.Join(
		dir,
		"inference-usage",
		fmt.Sprintf("%x", digest),
		"v1.json",
	), nil
}

func startPersistentInferenceUsage(
	ctx context.Context,
	dir string,
	master string,
) {

	path, err := inferenceUsageStoragePath(
		dir,
		master,
	)

	if err != nil {

		localInferenceUsage.mu.Lock()

		localInferenceUsage.persistence.status =
			"identity_unavailable"

		localInferenceUsage.mu.Unlock()

		log.Print(
			"Inference usage: persistence identity unavailable",
		)

		return
	}

	if err := localInferenceUsage.configurePersistence(
		path,
	); err != nil {

		log.Print(
			"Inference usage: existing persistent state unavailable; session accounting retained",
		)

		return
	}

	go func() {

		ticker := time.NewTicker(
			usageFlushInterval,
		)

		defer ticker.Stop()

		failed := false

		flush := func() {

			err := localInferenceUsage.flushPersistence()

			if err != nil && !failed {

				log.Print(
					"Inference usage: persistent save failed",
				)
			}

			if err == nil && failed {

				log.Print(
					"Inference usage: persistent save recovered",
				)
			}

			failed = err != nil
		}

		for {
			select {

			case <-ctx.Done():

				flush()

				return

			case <-ticker.C:

				flush()
			}
		}
	}()
}
