package main

import "testing"

func TestPersistentRejectedUpdate(t *testing.T) {
	t.Setenv("AI_CLUSTER_SKIP_SEQUENCE", "")

	dir := t.TempDir()

	if isUpdateRejected(dir, 7) {
		t.Fatal("Unexpected rejection")
	}

	if err := rejectUpdate(dir, 7); err != nil {
		t.Fatal(err)
	}

	if !isUpdateRejected(dir, 7) {
		t.Fatal("Rejected sequence was not persisted")
	}

	if isUpdateRejected(dir, 8) {
		t.Fatal("Newer sequence incorrectly rejected")
	}
}

func TestRejectedUpdateEnvironment(t *testing.T) {
	t.Setenv("AI_CLUSTER_SKIP_SEQUENCE", "7")

	dir := t.TempDir()

	if !isUpdateRejected(dir, 7) {
		t.Fatal("Environment rejection ignored")
	}

	if isUpdateRejected(dir, 8) {
		t.Fatal("Incorrect sequence rejected")
	}
}

func TestRejectInvalidSequence(t *testing.T) {
	if err := rejectUpdate(t.TempDir(), 0); err == nil {
		t.Fatal("Invalid sequence accepted")
	}
}
