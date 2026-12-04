package main

import (
	"ai-cluster/ipc"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func historyTestSample(
	id uint64,
	state string,
	finished time.Time,
) ipc.InferenceAttemptSample {

	start := finished.Add(-time.Second)

	sample := ipc.InferenceAttemptSample{
		ID: id,

		ModelID: "test-model",

		RuntimeID: "test-runtime",

		State: state,

		StartedAt: start,

		FinishedAt: &finished,

		ElapsedMS: 1000,
	}

	if state == "completed" {

		input := uint64(100)

		output := uint64(50)

		sample.InputTokens = &input

		sample.OutputTokens = &output
	}

	return sample
}

func TestInferenceHistoryRollingWindows(
	t *testing.T,
) {

	now := time.Now().UTC().Truncate(time.Minute)

	history := newInferenceHistory(
		"", now.Add(-10*24*time.Hour),
	)

	history.record(
		historyTestSample(
			1, "completed",
			now.Add(-8*24*time.Hour),
		),
	)

	history.record(
		historyTestSample(
			2, "failed",
			now.Add(-48*time.Hour),
		),
	)

	history.record(
		historyTestSample(
			3, "completed",
			now.Add(-2*time.Hour),
		),
	)

	history.record(
		historyTestSample(
			4, "cancelled",
			now.Add(-time.Hour),
		),
	)

	history.record(
		historyTestSample(
			5, "timed_out", now,
		),
	)

	result, recent := history.snapshot(now)

	daily := result.Last24Hours.Totals

	if daily.Completed != 1 ||
		daily.Cancelled != 1 ||
		daily.TimedOut != 1 ||
		daily.Failed != 0 ||
		daily.InputTokens != 100 ||
		daily.OutputTokens != 50 {

		t.Fatalf("incorrect daily totals: %+v", daily)
	}

	weekly := result.Last7Days.Totals

	if weekly.Completed != 1 ||
		weekly.Failed != 1 ||
		weekly.Cancelled != 1 ||
		weekly.TimedOut != 1 {

		t.Fatalf("incorrect weekly totals: %+v", weekly)
	}

	if result.Lifetime.Completed != 2 ||
		result.Lifetime.InputTokens != 200 ||
		result.Lifetime.OutputTokens != 100 {

		t.Fatalf(
			"incorrect lifetime totals: %+v",
			result.Lifetime,
		)
	}

	if len(recent) != 5 ||
		recent[0].ID != 5 {

		t.Fatal("incorrect recent history ordering")
	}
}

func TestInferenceHistoryRestart(
	t *testing.T,
) {

	path := filepath.Join(
		t.TempDir(), "v1.json",
	)

	now := time.Now().UTC()

	first := newInferenceHistory(
		path, now.Add(-time.Hour),
	)

	first.record(
		historyTestSample(
			1, "completed", now,
		),
	)

	if err := first.flush(); err != nil {
		t.Fatal(err)
	}

	second := newInferenceHistory(
		path, now,
	)

	restored, recent := second.snapshot(now)

	if restored.Persistence != "ready" ||
		restored.Lifetime.Completed != 1 ||
		restored.Lifetime.InputTokens != 100 ||
		len(recent) != 1 {

		t.Fatal("history not restored")
	}

	// IDs are session-local. Reusing ID 1 after
	// restarting must not replace the prior attempt.
	second.record(
		historyTestSample(
			1, "completed",
			now.Add(time.Millisecond),
		),
	)

	if err := second.flush(); err != nil {
		t.Fatal(err)
	}

	if err := second.flush(); err != nil {
		t.Fatal(err)
	}

	third := newInferenceHistory(
		path, now,
	)

	restored, recent = third.snapshot(
		now.Add(time.Second),
	)

	if restored.Lifetime.Completed != 2 ||
		restored.Lifetime.InputTokens != 200 ||
		restored.Lifetime.OutputTokens != 100 ||
		len(recent) != 2 {

		t.Fatal("duplicate or lost restart accounting")
	}
}

func TestInferenceHistoryCorruption(
	t *testing.T,
) {

	path := filepath.Join(
		t.TempDir(), "v1.json",
	)

	original := []byte("{damaged-history")

	if err := os.WriteFile(
		path, original, 0600,
	); err != nil {

		t.Fatal(err)
	}

	now := time.Now()

	history := newInferenceHistory(
		path, now,
	)

	history.record(
		historyTestSample(
			1, "completed", now,
		),
	)

	result, _ := history.snapshot(now)

	if result.Persistence != "invalid_history" ||
		result.Lifetime.Completed != 1 {

		t.Fatal("corruption not handled safely")
	}

	if err := history.flush(); err != nil {
		t.Fatal(err)
	}

	retained, err := os.ReadFile(path)

	if err != nil ||
		string(retained) != string(original) {

		t.Fatal("damaged history was overwritten")
	}
}

func TestInferenceHistoryRetention(
	t *testing.T,
) {

	history := newInferenceHistory(
		"", time.Now(),
	)

	start := time.Now().Add(
		-10 * 24 * time.Hour,
	).Truncate(time.Minute)

	count := inferenceHistoryMinutes + 100

	for i := 0; i < count; i++ {

		history.record(
			historyTestSample(
				uint64(i+1),
				"completed",
				start.Add(
					time.Duration(i)*time.Minute,
				),
			),
		)
	}

	now := start.Add(
		time.Duration(count-1) * time.Minute,
	)

	result, recent := history.snapshot(now)

	if len(history.data.Buckets) !=
		inferenceHistoryMinutes {

		t.Fatal("bucket retention limit incorrect")
	}

	if len(recent) != inferenceAttemptRecentLimit {

		t.Fatal("recent attempt limit incorrect")
	}

	if result.Lifetime.Completed != uint64(count) {

		t.Fatal("retention changed lifetime accounting")
	}

	if result.Last7Days.Totals.Completed !=
		uint64(inferenceHistoryMinutes) {

		t.Fatal("incorrect seven-day count")
	}

	if result.Last24Hours.Totals.Completed !=
		1440 {

		t.Fatal("incorrect daily count")
	}
}
