package main

import (
	"ai-cluster/ipc"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func newTestOperationTracker() *localOperationTracker {

	return &localOperationTracker{
		transfers: make(map[string]*localTransfer),
	}
}

func TestLocalOperationsPartialProgress(t *testing.T) {

	tracker := newTestOperationTracker()

	path := filepath.Join(
		t.TempDir(),
		"artifact.part",
	)

	if err := os.WriteFile(
		path,
		make([]byte, 100),
		0600,
	); err != nil {

		t.Fatal(err)
	}

	id := tracker.begin(
		"model",
		"model.gguf",
		1000,
		path,
	)

	entry := tracker.transfers[id]

	entry.previousAt = time.Now().Add(
		-2 * time.Second,
	)

	if err := os.Truncate(path, 500); err != nil {
		t.Fatal(err)
	}

	snapshot := tracker.snapshot()

	if len(snapshot.Transfers) != 1 {
		t.Fatal("missing transfer")
	}

	transfer := snapshot.Transfers[0]

	if transfer.ReceivedBytes != 500 ||
		transfer.State != "downloading" ||
		transfer.BytesPerSecond == nil ||
		*transfer.BytesPerSecond <= 0 ||
		transfer.ETASeconds == nil {

		t.Fatalf("invalid progress: %+v", transfer)
	}
}

func TestLocalOperationsRequiresVerification(t *testing.T) {

	tracker := newTestOperationTracker()

	path := filepath.Join(
		t.TempDir(),
		"artifact.part",
	)

	if err := os.WriteFile(
		path,
		make([]byte, 100),
		0600,
	); err != nil {

		t.Fatal(err)
	}

	id := tracker.begin(
		"model",
		"model.gguf",
		100,
		path,
	)

	before := tracker.snapshot().Transfers[0]

	if before.State != "verifying" {
		t.Fatal("full partial incorrectly marked verified")
	}

	tracker.finish(id, nil)

	after := tracker.snapshot().Transfers[0]

	if after.State != "verified" ||
		after.FinishedAt == "" {

		t.Fatal("verified completion missing")
	}
}

func TestLocalOperationsInterruptedTransfer(t *testing.T) {

	tracker := newTestOperationTracker()

	id := tracker.begin(
		"update",
		"worker.exe",
		100,
		filepath.Join(t.TempDir(), "update.part"),
	)

	tracker.finish(
		id,
		context.Canceled,
	)

	transfer := tracker.snapshot().Transfers[0]

	if transfer.State != "interrupted" ||
		transfer.ReceivedBytes == transfer.TotalBytes {

		t.Fatal("interrupted transfer fabricated completion")
	}
}

func TestLocalOperationsBoundedHistory(t *testing.T) {

	tracker := newTestOperationTracker()

	for i := 0; i < 100; i++ {

		id := tracker.begin(
			"runtime",
			"runtime.zip",
			100,
			"",
		)

		tracker.finish(id, nil)
	}

	result := tracker.snapshot()

	if len(result.Transfers) > localOperationHistoryLimit ||
		len(result.Events) > localEventHistoryLimit {

		t.Fatal("unbounded operation history")
	}

	message, err := ipc.NewResponse(
		"test",
		result,
	)

	if err != nil {
		t.Fatal(err)
	}

	if _, err := ipc.Frame(message); err != nil {
		t.Fatalf("operation history exceeds IPC limit: %v", err)
	}
}

func TestLocalOperationsSanitizedFilename(t *testing.T) {

	name := operationDisplayName(
		"C:\\private\\directory\\artifact.gguf",
	)

	if name != "artifact.gguf" {
		t.Fatal("local path exposed")
	}
}
