package main

import (
	"ai-cluster/ipc"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const localOperationHistoryLimit = 32
const localEventHistoryLimit = 64

type localTransfer struct {
	snapshot ipc.TransferSnapshot

	path string

	previousBytes int64
	previousAt    time.Time

	sequence uint64
}

type localOperationTracker struct {
	mu sync.Mutex

	nextID uint64

	transfers map[string]*localTransfer

	events []ipc.OperationEvent
}

var localOperations = &localOperationTracker{
	transfers: make(map[string]*localTransfer),
}

func operationTimestamp(t time.Time) string {
	return t.UTC().Format(time.RFC3339Nano)
}

func operationDisplayName(value string) string {

	value = strings.ReplaceAll(value, "\\", "/")
	value = filepath.Base(value)

	value = strings.Map(
		func(r rune) rune {

			if r < 32 || r == 127 {
				return -1
			}

			return r
		},
		value,
	)

	chars := []rune(value)

	if len(chars) > 160 {
		value = string(chars[:160])
	}

	if value == "" || value == "." || value == "/" {
		return "Artifact"
	}

	return value
}

func (t *localOperationTracker) addEventLocked(
	category string,
	level string,
	message string,
) {

	t.events = append(
		t.events,
		ipc.OperationEvent{
			At:       operationTimestamp(time.Now()),
			Category: category,
			Level:    level,
			Message:  message,
		},
	)

	if len(t.events) > localEventHistoryLimit {

		t.events = append(
			[]ipc.OperationEvent(nil),
			t.events[len(t.events)-localEventHistoryLimit:]...,
		)
	}
}

func (t *localOperationTracker) pruneLocked() {

	completed := make([]*localTransfer, 0)

	for _, entry := range t.transfers {

		if entry.snapshot.FinishedAt != "" {
			completed = append(completed, entry)
		}
	}

	sort.Slice(
		completed,
		func(i, j int) bool {
			return completed[i].sequence <
				completed[j].sequence
		},
	)

	for len(completed) > localOperationHistoryLimit {

		delete(
			t.transfers,
			completed[0].snapshot.ID,
		)

		completed = completed[1:]
	}
}

func (t *localOperationTracker) begin(
	kind string,
	name string,
	total int64,
	path string,
) string {

	t.mu.Lock()
	defer t.mu.Unlock()

	t.nextID++

	id := fmt.Sprintf("transfer-%d", t.nextID)

	now := time.Now()

	received := int64(0)

	if info, err := os.Lstat(path); err == nil &&
		info.Mode().IsRegular() &&
		info.Size() >= 0 &&
		info.Size() <= total {

		received = info.Size()
	}

	entry := &localTransfer{
		snapshot: ipc.TransferSnapshot{
			ID:    id,
			Kind:  kind,
			Name:  operationDisplayName(name),
			State: "preparing",

			ReceivedBytes: received,
			TotalBytes:    total,

			StartedAt: operationTimestamp(now),
			UpdatedAt: operationTimestamp(now),
		},

		path: path,

		previousBytes: received,
		previousAt:    now,

		sequence: t.nextID,
	}

	t.transfers[id] = entry

	t.addEventLocked(
		kind,
		"info",
		"Preparing "+entry.snapshot.Name,
	)

	return id
}

func (t *localOperationTracker) updateLocked(
	entry *localTransfer,
	now time.Time,
) {

	if entry.snapshot.FinishedAt != "" {
		return
	}

	info, err := os.Lstat(entry.path)

	if err != nil ||
		!info.Mode().IsRegular() ||
		info.Size() < 0 ||
		info.Size() > entry.snapshot.TotalBytes {

		entry.snapshot.BytesPerSecond = nil
		entry.snapshot.ETASeconds = nil

		return
	}

	received := info.Size()

	entry.snapshot.ReceivedBytes = received
	entry.snapshot.UpdatedAt = operationTimestamp(now)

	elapsed := now.Sub(entry.previousAt)

	if received == entry.snapshot.TotalBytes {

		entry.snapshot.State = "verifying"
		entry.snapshot.BytesPerSecond = nil
		entry.snapshot.ETASeconds = nil

	} else {

		entry.snapshot.State = "downloading"

		if received < entry.previousBytes {

			// Server may have rejected Range and
			// restarted the partial download.
			entry.snapshot.BytesPerSecond = nil
			entry.snapshot.ETASeconds = nil

		} else if elapsed >= time.Second {

			speed := float64(
				received-entry.previousBytes,
			) / elapsed.Seconds()

			entry.snapshot.BytesPerSecond = sensorPtr(speed)

			entry.snapshot.ETASeconds = nil

			if speed > 0 {

				remaining := float64(
					entry.snapshot.TotalBytes - received,
				)

				entry.snapshot.ETASeconds =
					sensorPtr(remaining / speed)
			}
		}
	}

	if elapsed >= time.Second ||
		received < entry.previousBytes {

		entry.previousBytes = received
		entry.previousAt = now
	}
}

func (t *localOperationTracker) finish(
	id string,
	err error,
) {

	t.mu.Lock()
	defer t.mu.Unlock()

	entry := t.transfers[id]

	if entry == nil ||
		entry.snapshot.FinishedAt != "" {

		return
	}

	now := time.Now()

	t.updateLocked(entry, now)

	level := "info"

	switch {

	case err == nil:

		entry.snapshot.State = "verified"

		entry.snapshot.ReceivedBytes =
			entry.snapshot.TotalBytes

	case errors.Is(err, context.Canceled) ||
		errors.Is(err, context.DeadlineExceeded):

		entry.snapshot.State = "interrupted"
		level = "warning"

	default:

		entry.snapshot.State = "failed"
		level = "error"
	}

	entry.snapshot.FinishedAt =
		operationTimestamp(now)

	entry.snapshot.UpdatedAt =
		entry.snapshot.FinishedAt

	entry.snapshot.BytesPerSecond = nil
	entry.snapshot.ETASeconds = nil

	// Never expose arbitrary error strings, source
	// URLs, signed query parameters or local paths.
	t.addEventLocked(
		entry.snapshot.Kind,
		level,
		entry.snapshot.Name+
			": "+entry.snapshot.State,
	)

	t.pruneLocked()
}

func (t *localOperationTracker) snapshot() ipc.OperationsSnapshot {

	t.mu.Lock()
	defer t.mu.Unlock()

	now := time.Now()

	entries := make(
		[]*localTransfer,
		0,
		len(t.transfers),
	)

	for _, entry := range t.transfers {

		t.updateLocked(entry, now)

		entries = append(entries, entry)
	}

	sort.Slice(entries, func(i, j int) bool {

		activeI := entries[i].snapshot.FinishedAt == ""
		activeJ := entries[j].snapshot.FinishedAt == ""

		if activeI != activeJ {
			return activeI
		}

		return entries[i].sequence > entries[j].sequence
	})

	// Keep the IPC response comfortably below 64 KiB.
	if len(entries) > localOperationHistoryLimit {
		entries = entries[:localOperationHistoryLimit]
	}

	result := ipc.OperationsSnapshot{
		Transfers: make(
			[]ipc.TransferSnapshot,
			0,
			len(entries),
		),

		Events: make(
			[]ipc.OperationEvent,
			0,
			len(t.events),
		),

		MeasuredAt: operationTimestamp(now),
	}

	for _, entry := range entries {

		result.Transfers = append(
			result.Transfers,
			entry.snapshot,
		)
	}

	for i := len(t.events) - 1; i >= 0; i-- {

		result.Events = append(
			result.Events,
			t.events[i],
		)
	}

	// The transport has a 64 KiB hard frame limit.
	// Reserve space for the response envelope.
	const budget = ipc.MaxMessageSize - 4096

	for {

		encoded, err := json.Marshal(result)

		if err == nil && len(encoded) <= budget {
			break
		}

		// Remove the oldest events first, preserving
		// current transfer information where possible.
		if len(result.Events) > 0 {

			result.Events =
				result.Events[:len(result.Events)-1]

			continue
		}

		if len(result.Transfers) > 0 {

			result.Transfers =
				result.Transfers[:len(result.Transfers)-1]

			continue
		}

		break
	}

	return result
}
