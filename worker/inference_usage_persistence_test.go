package main

import (
	"ai-cluster/protocol"

	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestInferenceUsagePersistenceRestart(t *testing.T) {

	path := filepath.Join(
		t.TempDir(),
		"usage",
		"v1.json",
	)

	now := time.Now().UTC()

	first := inferenceUsageLedger{
		startedAt: now,
	}

	if err := first.configurePersistence(path); err != nil {
		t.Fatal(err)
	}

	result := protocol.InferenceResult{
		ModelID:         "fixture-model",
		ContextTokens:   4096,
		PromptTokens:    100,
		GeneratedTokens: 50,

		PromptTokensPerSecond: 500,
		TokensPerSecond:       25,

		GenerationMS: 2000,
		DurationMS:   2200,

		Text: "PRIVATE_OUTPUT_MUST_NOT_BE_PERSISTED",
	}

	first.record(result, false, now)
	first.record(result, true, now)

	before := first.snapshot(now)

	if before.PersistenceStatus != "pending" ||
		before.Lifetime == nil ||
		before.Lifetime.TotalTokens != 150 {

		t.Fatal("incorrect pending lifetime totals")
	}

	if err := first.flushPersistence(); err != nil {
		t.Fatal(err)
	}

	if err := first.flushPersistence(); err != nil {
		t.Fatal(err)
	}

	after := first.snapshot(now)

	if after.PersistenceStatus != "ready" ||
		after.LastSavedAt == nil {

		t.Fatal("save status not updated")
	}

	second := inferenceUsageLedger{
		startedAt: now.Add(time.Second),
	}

	if err := second.configurePersistence(path); err != nil {
		t.Fatal(err)
	}

	recovered := second.snapshot(now)

	if recovered.RuntimeCompletions != 0 ||
		recovered.TotalTokens != 0 ||
		recovered.Lifetime == nil ||
		recovered.Lifetime.TotalTokens != 150 ||
		recovered.Lifetime.RuntimeCompletions != 1 {

		t.Fatal("restart accounting incorrect")
	}

	second.record(result, false, now)

	if err := second.flushPersistence(); err != nil {
		t.Fatal(err)
	}

	state, err := readUsageState(path)

	if err != nil {
		t.Fatal(err)
	}

	if state.Totals.RuntimeCompletions != 2 ||
		state.Totals.TotalTokens != 300 ||
		state.Totals.RuntimeDurationMS != 4400 {

		t.Fatal("persistent totals duplicated or lost")
	}

	raw, err := os.ReadFile(path)

	if err != nil {
		t.Fatal(err)
	}

	// The stored document must contain only the
	// approved aggregate fields.
	if len(raw) > usagePersistenceLimit {

		t.Fatal("unexpected persistent document size")
	}

	for _, forbidden := range []string{
		"PRIVATE_OUTPUT_MUST_NOT_BE_PERSISTED",
		"fixture-model",
	} {

		if containsUsageFixture(raw, forbidden) {

			t.Fatal("private execution detail persisted")
		}
	}
}

func containsUsageFixture(
	data []byte,
	text string,
) bool {

	for i := 0; i+len(text) <= len(data); i++ {

		if string(data[i:i+len(text)]) == text {
			return true
		}
	}

	return false
}

func TestInferenceUsagePersistenceCorruption(t *testing.T) {

	path := filepath.Join(
		t.TempDir(),
		"v1.json",
	)

	original := []byte(
		`{"version":1,"invalid":true}`,
	)

	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}

	ledger := inferenceUsageLedger{
		startedAt: time.Now().UTC(),
	}

	if err := ledger.configurePersistence(path); err == nil {

		t.Fatal("invalid state accepted")
	}

	if err := ledger.flushPersistence(); err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(path)

	if err != nil {
		t.Fatal(err)
	}

	if string(raw) != string(original) {

		t.Fatal("corrupt ledger overwritten")
	}

	snapshot := ledger.snapshot(time.Now())

	if snapshot.Lifetime != nil ||
		snapshot.PersistenceStatus != "read_error" {

		t.Fatal("corrupt ledger presented as valid")
	}
}

func TestInferenceUsagePersistenceIsolation(t *testing.T) {

	dir := t.TempDir()

	if err := os.WriteFile(
		filepath.Join(dir, "node.id"),
		[]byte("00112233445566778899aabbccddeeff"),
		0600,
	); err != nil {

		t.Fatal(err)
	}

	first, err := inferenceUsageStoragePath(
		dir,
		"https://example.invalid/dev",
	)

	if err != nil {
		t.Fatal(err)
	}

	second, err := inferenceUsageStoragePath(
		dir,
		"https://example.invalid/prod",
	)

	if err != nil {
		t.Fatal(err)
	}

	if first == second {

		t.Fatal("Master usage namespaces collided")
	}

	if err := os.WriteFile(
		filepath.Join(dir, "node.id"),
		[]byte("ffeeddccbbaa99887766554433221100"),
		0600,
	); err != nil {

		t.Fatal(err)
	}

	third, err := inferenceUsageStoragePath(
		dir,
		"https://example.invalid/dev",
	)

	if err != nil {
		t.Fatal(err)
	}

	if third == first {

		t.Fatal("Worker usage namespaces collided")
	}
}
