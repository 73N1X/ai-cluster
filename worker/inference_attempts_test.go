package main

import (
	"ai-cluster/protocol"
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestInferenceAttemptLifecycle(t *testing.T) {

	var tracker inferenceAttemptTracker

	now := time.Now()

	id := tracker.begin(
		"test-model",
		"test-runtime",
		true,
		false,
		now,
	)

	tracker.firstOutput(
		id, now.Add(150*time.Millisecond),
	)

	tracker.firstOutput(
		id, now.Add(400*time.Millisecond),
	)

	active := tracker.snapshot(
		now.Add(time.Second),
	)

	if active.ActiveCount != 1 ||
		len(active.Active) != 1 {

		t.Fatal("active attempt not reported")
	}

	sample := active.Active[0]

	if sample.FirstOutputMS == nil ||
		*sample.FirstOutputMS != 150 {

		t.Fatal("first output timestamp changed")
	}

	result := protocol.InferenceResult{
		ContextTokens:         4096,
		PromptTokens:          128,
		GeneratedTokens:       64,
		PromptTokensPerSecond: 512,
		TokensPerSecond:       32,
	}

	tracker.finish(
		id, result, nil,
		now.Add(2*time.Second),
	)

	// Duplicate terminal notification must be ignored.
	tracker.finish(
		id, result, nil,
		now.Add(3*time.Second),
	)

	final := tracker.snapshot(
		now.Add(4 * time.Second),
	)

	if final.ActiveCount != 0 ||
		final.Counters.Completed != 1 ||
		final.Counters.Started != 1 ||
		len(final.Recent) != 1 {

		t.Fatalf(
			"incorrect terminal counters: %+v",
			final.Counters,
		)
	}

	completed := final.Recent[0]

	if completed.InputTokens == nil ||
		*completed.InputTokens != 128 ||
		completed.OutputTokens == nil ||
		*completed.OutputTokens != 64 {

		t.Fatal("validated token metrics missing")
	}
}

func TestInferenceAttemptTerminalStates(t *testing.T) {

	var tracker inferenceAttemptTracker

	now := time.Now()

	for _, err := range []error{
		errors.New("sensitive error must not be stored"),
		context.Canceled,
		context.DeadlineExceeded,
	} {

		id := tracker.begin(
			"model",
			"runtime",
			false,
			false,
			now,
		)

		tracker.finish(
			id,
			protocol.InferenceResult{},
			err,
			now.Add(time.Second),
		)
	}

	ignored := tracker.begin(
		"benchmark",
		"runtime",
		false,
		true,
		now,
	)

	if ignored != 0 {
		t.Fatal("benchmark was counted")
	}

	final := tracker.snapshot(now.Add(time.Second))

	c := final.Counters

	if c.Started != 3 ||
		c.Failed != 1 ||
		c.Cancelled != 1 ||
		c.TimedOut != 1 ||
		c.Completed != 0 ||
		final.ActiveCount != 0 {

		t.Fatalf("incorrect outcomes: %+v", c)
	}

	for _, sample := range final.Recent {

		if sample.InputTokens != nil ||
			sample.OutputTokens != nil ||
			sample.FirstOutputMS != nil {

			t.Fatal("unmeasured metrics were fabricated")
		}
	}
}

func TestInferenceAttemptConcurrentAccounting(t *testing.T) {

	var tracker inferenceAttemptTracker

	const count = 100

	var wg sync.WaitGroup

	for i := 0; i < count; i++ {

		wg.Add(1)

		go func() {

			defer wg.Done()

			now := time.Now()

			id := tracker.begin(
				"model",
				"runtime",
				true,
				false,
				now,
			)

			tracker.firstOutput(id, time.Now())

			_ = tracker.snapshot(time.Now())

			tracker.finish(
				id,
				protocol.InferenceResult{},
				context.Canceled,
				time.Now(),
			)
		}()
	}

	wg.Wait()

	final := tracker.snapshot(time.Now())

	if final.Counters.Started != count ||
		final.Counters.Cancelled != count ||
		final.ActiveCount != 0 {

		t.Fatalf(
			"concurrent accounting mismatch: %+v",
			final.Counters,
		)
	}

	if len(final.Recent) !=
		inferenceAttemptRecentLimit {

		t.Fatal("recent history limit not enforced")
	}
}

func TestInferenceAttemptActiveLimit(t *testing.T) {

	var tracker inferenceAttemptTracker

	now := time.Now()

	for i := 0; i < 30; i++ {

		tracker.begin(
			"model",
			"runtime",
			true,
			false,
			now,
		)
	}

	final := tracker.snapshot(now)

	if final.ActiveCount != 30 ||
		!final.ActiveTruncated ||
		len(final.Active) != inferenceAttemptActiveLimit {

		t.Fatal("active snapshot limit incorrect")
	}
}
