package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInferenceSlotDirectoryCleanup(t *testing.T) {
	directory, err := os.MkdirTemp(
		t.TempDir(), "slots-*",
	)

	if err != nil {
		t.Fatal(err)
	}

	file := filepath.Join(directory, "test.bin")

	if err := os.WriteFile(
		file, []byte("test"), 0600,
	); err != nil {
		t.Fatal(err)
	}

	engine := &persistentInferenceEngine{
		slotDirectory: directory,
	}

	if err := engine.close(); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(directory); !os.IsNotExist(err) {
		t.Fatal("Slot directory was not removed")
	}

	if engine.slotDirectory != "" {
		t.Fatal("Slot directory identity retained")
	}

	if err := engine.close(); err != nil {
		t.Fatal("Repeated cleanup failed", err)
	}

	if !engine.retired {
		t.Fatal("Closed engine was not retired")
	}
}

func TestInferenceSlotDirectoryEmptyCleanup(t *testing.T) {
	engine := &persistentInferenceEngine{}

	if err := engine.cleanupSlotDirectory(); err != nil {
		t.Fatal(err)
	}
}
