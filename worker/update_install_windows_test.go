//go:build windows

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReplaceUpdateFile(t *testing.T) {
	dir := t.TempDir()

	source := filepath.Join(dir, "new.exe")
	target := filepath.Join(dir, "worker.exe")

	if err := os.WriteFile(source, []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(target, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}

	if err := replaceUpdateFile(source, target); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}

	if string(data) != "new" {
		t.Fatal("Incorrect replacement content")
	}

	if _, err := os.Stat(source); !os.IsNotExist(err) {
		t.Fatal("Source file was not moved")
	}
}
