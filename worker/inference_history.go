package main

import (
	"ai-cluster/ipc"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const inferenceHistoryVersion = 1

const inferenceHistoryMaxBytes = 4 * 1024 * 1024

const inferenceHistoryMinutes = 7 * 24 * 60

type inferenceHistoryDisk struct {
	Version int `json:"version"`

	ObservedSince time.Time `json:"observed_since"`

	SavedAt time.Time `json:"saved_at"`

	Lifetime ipc.InferenceHistoryTotals `json:"lifetime"`

	Buckets map[int64]ipc.InferenceHistoryTotals `json:"buckets"`

	Recent []ipc.InferenceAttemptSample `json:"recent"`
}

type inferenceHistory struct {
	mu sync.Mutex

	flushMu sync.Mutex

	path string

	data inferenceHistoryDisk

	status string

	revision      uint64
	savedRevision uint64
}

func mergeInferenceHistoryTotals(
	a, b ipc.InferenceHistoryTotals,
) ipc.InferenceHistoryTotals {

	return ipc.InferenceHistoryTotals{
		Completed: a.Completed + b.Completed,
		Failed:    a.Failed + b.Failed,
		Cancelled: a.Cancelled + b.Cancelled,
		TimedOut:  a.TimedOut + b.TimedOut,

		InputTokens:  a.InputTokens + b.InputTokens,
		OutputTokens: a.OutputTokens + b.OutputTokens,
	}
}

func historyTotalsWithin(
	a, b ipc.InferenceHistoryTotals,
) bool {

	return a.Completed <= b.Completed &&
		a.Failed <= b.Failed &&
		a.Cancelled <= b.Cancelled &&
		a.TimedOut <= b.TimedOut &&
		a.InputTokens <= b.InputTokens &&
		a.OutputTokens <= b.OutputTokens
}

func validHistoryTotals(
	totals ipc.InferenceHistoryTotals,
) bool {

	const limit uint64 = 1 << 50

	if totals.Completed == 0 &&
		(totals.InputTokens != 0 ||
			totals.OutputTokens != 0) {

		return false
	}

	return historyTotalsWithin(
		totals,
		ipc.InferenceHistoryTotals{
			Completed:    limit,
			Failed:       limit,
			Cancelled:    limit,
			TimedOut:     limit,
			InputTokens:  limit,
			OutputTokens: limit,
		},
	)
}

func validHistoricalAttempt(
	sample ipc.InferenceAttemptSample,
) bool {

	if sample.ID == 0 ||
		sample.StartedAt.IsZero() ||
		sample.FinishedAt == nil ||
		sample.FinishedAt.Before(sample.StartedAt) ||
		sample.ElapsedMS < 0 {

		return false
	}

	if sample.ModelID !=
		safeInferenceAttemptLabel(sample.ModelID) ||
		sample.RuntimeID !=
			safeInferenceAttemptLabel(sample.RuntimeID) {

		return false
	}

	switch sample.State {

	case "completed":

	case "failed", "cancelled", "timed_out":

		if sample.InputTokens != nil ||
			sample.OutputTokens != nil ||
			sample.PrefillTokensPerSecond != nil ||
			sample.DecodeTokensPerSecond != nil {

			return false
		}

	default:

		return false
	}

	if (sample.InputTokens == nil) !=
		(sample.OutputTokens == nil) {

		return false
	}

	if sample.FirstOutputMS != nil {

		if !sample.Streaming ||
			*sample.FirstOutputMS < 0 ||
			*sample.FirstOutputMS > sample.ElapsedMS {

			return false
		}
	}

	for _, value := range []*float64{
		sample.PrefillTokensPerSecond,
		sample.DecodeTokensPerSecond,
	} {

		if value != nil &&
			!validInferenceMetric(*value) {

			return false
		}
	}

	return true
}

func validInferenceHistoryDisk(
	data inferenceHistoryDisk,
) bool {

	if data.Version != inferenceHistoryVersion ||
		data.ObservedSince.IsZero() ||
		data.SavedAt.IsZero() ||
		data.SavedAt.Before(data.ObservedSince) ||
		len(data.Buckets) > inferenceHistoryMinutes ||
		len(data.Recent) > inferenceAttemptRecentLimit ||
		!validHistoryTotals(data.Lifetime) {

		return false
	}

	var summed ipc.InferenceHistoryTotals

	for minute, totals := range data.Buckets {

		if minute < 0 ||
			minute%60 != 0 ||
			!validHistoryTotals(totals) {

			return false
		}

		summed = mergeInferenceHistoryTotals(
			summed, totals,
		)

		if !historyTotalsWithin(
			summed, data.Lifetime,
		) {

			return false
		}
	}

	for _, sample := range data.Recent {

		if !validHistoricalAttempt(sample) {
			return false
		}
	}

	return true
}

func newInferenceHistory(
	path string,
	now time.Time,
) *inferenceHistory {

	h := &inferenceHistory{
		path: path,

		status: "ready",

		revision: 1,

		data: inferenceHistoryDisk{
			Version: inferenceHistoryVersion,

			ObservedSince: now.UTC(),

			Buckets: make(
				map[int64]ipc.InferenceHistoryTotals,
			),
		},
	}

	if path == "" {

		h.status = "memory_only"

		return h
	}

	f, err := os.Open(path)

	if errors.Is(err, os.ErrNotExist) {
		return h
	}

	if err != nil {

		h.path = ""
		h.status = "read_failed"

		return h
	}

	defer f.Close()

	raw, err := io.ReadAll(
		io.LimitReader(
			f, inferenceHistoryMaxBytes+1,
		),
	)

	var loaded inferenceHistoryDisk

	if err != nil ||
		len(raw) > inferenceHistoryMaxBytes ||
		json.Unmarshal(raw, &loaded) != nil ||
		!validInferenceHistoryDisk(loaded) {

		// Preserve damaged or unsupported files.
		// Continue collecting only in memory.
		h.path = ""
		h.status = "invalid_history"

		return h
	}

	if loaded.Buckets == nil {

		loaded.Buckets = make(
			map[int64]ipc.InferenceHistoryTotals,
		)
	}

	h.data = loaded

	h.pruneLocked(now)

	return h
}

func historyMinute(now time.Time) int64 {

	return now.UTC().Truncate(time.Minute).Unix()
}

func (h *inferenceHistory) pruneLocked(
	now time.Time,
) {

	cutoff := historyMinute(now) -
		int64(inferenceHistoryMinutes-1)*60

	for minute := range h.data.Buckets {

		if minute < cutoff {

			delete(h.data.Buckets, minute)
		}
	}

	// Also bound the map if the system clock
	// changes substantially between samples.
	for len(h.data.Buckets) >
		inferenceHistoryMinutes {

		var oldest int64
		initialized := false

		for minute := range h.data.Buckets {

			if !initialized || minute < oldest {

				oldest = minute
				initialized = true
			}
		}

		delete(h.data.Buckets, oldest)
	}
}

func (h *inferenceHistory) record(
	sample ipc.InferenceAttemptSample,
) {

	if !validHistoricalAttempt(sample) {
		return
	}

	var totals ipc.InferenceHistoryTotals

	switch sample.State {

	case "completed":

		totals.Completed = 1

		if sample.InputTokens != nil {

			totals.InputTokens =
				*sample.InputTokens

			totals.OutputTokens =
				*sample.OutputTokens
		}

	case "failed":
		totals.Failed = 1

	case "cancelled":
		totals.Cancelled = 1

	case "timed_out":
		totals.TimedOut = 1
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	lifetime := mergeInferenceHistoryTotals(
		h.data.Lifetime, totals,
	)

	if !validHistoryTotals(lifetime) {
		return
	}

	minute := historyMinute(
		*sample.FinishedAt,
	)

	h.data.Lifetime = lifetime

	h.data.Buckets[minute] =
		mergeInferenceHistoryTotals(
			h.data.Buckets[minute],
			totals,
		)

	h.pruneLocked(*sample.FinishedAt)

	if len(h.data.Recent) >=
		inferenceAttemptRecentLimit {

		copy(
			h.data.Recent,
			h.data.Recent[1:],
		)

		h.data.Recent[len(h.data.Recent)-1] = sample

	} else {

		h.data.Recent = append(
			h.data.Recent, sample,
		)
	}

	h.revision++
}

func (h *inferenceHistory) snapshot(
	now time.Time,
) (
	*ipc.InferenceHistorySnapshot,
	[]ipc.InferenceAttemptSample,
) {

	h.mu.Lock()
	defer h.mu.Unlock()

	minute := historyMinute(now)

	from24 := minute - (24*60-1)*60

	from7 := minute -
		int64(inferenceHistoryMinutes-1)*60

	result := &ipc.InferenceHistorySnapshot{

		Scope: "native_attempt_history_since_enabled",

		ObservedSince: h.data.ObservedSince,

		BucketSeconds: 60,

		Lifetime: h.data.Lifetime,

		Persistence: h.status,

		PendingSave: h.path != "" &&
			h.revision != h.savedRevision,

		Last24Hours: ipc.InferenceHistoryWindow{
			From: time.Unix(from24, 0).UTC(),
			To:   now.UTC(),
		},

		Last7Days: ipc.InferenceHistoryWindow{
			From: time.Unix(from7, 0).UTC(),
			To:   now.UTC(),
		},
	}

	if !h.data.SavedAt.IsZero() {

		savedAt := h.data.SavedAt

		result.LastSavedAt = &savedAt
	}

	for timestamp, totals := range h.data.Buckets {

		if timestamp > minute {
			continue
		}

		if timestamp >= from24 {

			result.Last24Hours.Totals =
				mergeInferenceHistoryTotals(
					result.Last24Hours.Totals,
					totals,
				)
		}

		if timestamp >= from7 {

			result.Last7Days.Totals =
				mergeInferenceHistoryTotals(
					result.Last7Days.Totals,
					totals,
				)
		}
	}

	recent := make(
		[]ipc.InferenceAttemptSample,
		0,
		len(h.data.Recent),
	)

	for i := len(h.data.Recent) - 1; i >= 0; i-- {

		recent = append(
			recent, h.data.Recent[i],
		)
	}

	return result, recent
}

func (h *inferenceHistory) flush() error {

	h.flushMu.Lock()
	defer h.flushMu.Unlock()

	h.mu.Lock()

	if h.path == "" ||
		h.revision == h.savedRevision {

		h.mu.Unlock()

		return nil
	}

	// Copy under lock; perform serialization
	// and filesystem operations after releasing it.
	data := h.data

	revision := h.revision

	path := h.path

	data.SavedAt = time.Now().UTC()

	data.Buckets = make(
		map[int64]ipc.InferenceHistoryTotals,
		len(h.data.Buckets),
	)

	for minute, totals := range h.data.Buckets {

		data.Buckets[minute] = totals
	}

	data.Recent = append(
		[]ipc.InferenceAttemptSample(nil),
		h.data.Recent...,
	)

	h.mu.Unlock()

	err := writeInferenceHistory(path, data)

	h.mu.Lock()
	defer h.mu.Unlock()

	if err != nil {

		h.status = "write_failed"

		return err
	}

	h.data.SavedAt = data.SavedAt

	h.savedRevision = revision

	h.status = "ready"

	return nil
}

func writeInferenceHistory(
	path string,
	data inferenceHistoryDisk,
) error {

	if !validInferenceHistoryDisk(data) {

		return fmt.Errorf(
			"invalid inference history snapshot",
		)
	}

	raw, err := json.Marshal(data)

	if err != nil {
		return err
	}

	if len(raw) > inferenceHistoryMaxBytes {

		return fmt.Errorf(
			"inference history exceeds storage limit",
		)
	}

	directory := filepath.Dir(path)

	if err := os.MkdirAll(
		directory, 0700,
	); err != nil {

		return err
	}

	f, err := os.CreateTemp(
		directory, ".history-",
	)

	if err != nil {
		return err
	}

	temporary := f.Name()

	defer os.Remove(temporary)

	if _, err := f.Write(raw); err != nil {

		_ = f.Close()

		return err
	}

	if err := f.Sync(); err != nil {

		_ = f.Close()

		return err
	}

	if err := f.Close(); err != nil {

		return err
	}

	// If replacement fails, the next periodic flush
	// retries rather than resetting the history.
	return os.Rename(
		temporary, path,
	)
}

func startPersistentInferenceHistory(
	ctx context.Context,
	dir, master string,
) func() {

	identity := sha256.Sum256(
		[]byte(
			updateChannel + "\n" +
				strings.TrimRight(
					strings.TrimSpace(master), "/",
				),
		),
	)

	path := ""

	if strings.TrimSpace(dir) != "" &&
		strings.TrimSpace(master) != "" {

		path = filepath.Join(
			dir,
			"inference-intelligence",
			fmt.Sprintf("%x", identity),
			"v1.json",
		)
	}

	history := newInferenceHistory(
		path, time.Now(),
	)

	localInferenceAttempts.mu.Lock()

	localInferenceAttempts.history = history

	localInferenceAttempts.mu.Unlock()

	background, cancel := context.WithCancel(ctx)

	done := make(chan struct{})

	go func() {

		defer close(done)

		ticker := time.NewTicker(
			5 * time.Second,
		)

		defer ticker.Stop()

		flush := func() {

			if err := history.flush(); err != nil {

				log.Printf(
					"Inference history persistence failed: %v",
					err,
				)
			}
		}

		for {

			select {

			case <-ticker.C:

				flush()

			case <-background.Done():

				flush()

				return
			}
		}
	}()

	return func() {

		cancel()

		<-done

		// Capture results completed between
		// context cancellation and Worker cleanup.
		if err := history.flush(); err != nil {

			log.Printf(
				"Final inference history persistence failed: %v",
				err,
			)
		}
	}
}
