package main

import (
	"ai-cluster/ipc"
	"ai-cluster/protocol"
	"context"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
)

const inferenceAttemptRecentLimit = 24
const inferenceAttemptActiveLimit = 16

type trackedInferenceAttempt struct {
	sample  ipc.InferenceAttemptSample
	started time.Time
}

type inferenceAttemptTracker struct {
	history *inferenceHistory

	mu sync.Mutex

	nextID uint64

	counters ipc.InferenceAttemptCounters

	active map[uint64]*trackedInferenceAttempt

	recent []ipc.InferenceAttemptSample
}

var localInferenceAttempts inferenceAttemptTracker

func safeInferenceAttemptLabel(value string) string {

	value = strings.Map(
		func(r rune) rune {

			if unicode.IsControl(r) {
				return -1
			}

			return r
		},
		value,
	)

	// Keep IPC responses bounded.
	if len(value) > 256 {
		return ""
	}

	return value
}

func (t *inferenceAttemptTracker) begin(
	modelID, runtimeID string,
	streaming bool,
	benchmark bool,
	now time.Time,
) uint64 {

	if benchmark {
		return 0
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	if t.active == nil {

		t.active = make(
			map[uint64]*trackedInferenceAttempt,
		)
	}

	t.nextID++
	id := t.nextID

	t.counters.Started++

	t.active[id] = &trackedInferenceAttempt{

		started: now,

		sample: ipc.InferenceAttemptSample{
			ID: id,

			ModelID: safeInferenceAttemptLabel(
				modelID,
			),

			RuntimeID: safeInferenceAttemptLabel(
				runtimeID,
			),

			Streaming: streaming,
			State:     "awaiting_output",

			StartedAt: now.UTC(),
		},
	}

	return id
}

func (t *inferenceAttemptTracker) firstOutput(
	id uint64,
	now time.Time,
) {

	if id == 0 {
		return
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	attempt := t.active[id]

	if attempt == nil ||
		attempt.sample.FirstOutputMS != nil {

		return
	}

	elapsed := max(
		int64(0),
		now.Sub(attempt.started).Milliseconds(),
	)

	attempt.sample.FirstOutputMS = &elapsed
	attempt.sample.State = "output_received"
}

func (t *inferenceAttemptTracker) finish(
	id uint64,
	result protocol.InferenceResult,
	resultErr error,
	now time.Time,
) {

	if id == 0 {
		return
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	attempt := t.active[id]

	// Terminal accounting is idempotent.
	if attempt == nil {
		return
	}

	delete(t.active, id)

	sample := attempt.sample

	finished := now.UTC()

	sample.FinishedAt = &finished

	sample.ElapsedMS = max(
		int64(0),
		now.Sub(attempt.started).Milliseconds(),
	)

	switch {

	case resultErr == nil:

		sample.State = "completed"
		t.counters.Completed++

		if result.PromptTokens > 0 &&
			result.GeneratedTokens > 0 &&
			result.ContextTokens > 0 &&
			result.PromptTokens <= result.ContextTokens &&
			result.GeneratedTokens <=
				result.ContextTokens-result.PromptTokens {

			input := uint64(result.PromptTokens)
			output := uint64(result.GeneratedTokens)

			sample.InputTokens = &input
			sample.OutputTokens = &output
		}

		if validInferenceMetric(
			result.PromptTokensPerSecond,
		) {

			speed := result.PromptTokensPerSecond

			sample.PrefillTokensPerSecond = &speed
		}

		if validInferenceMetric(
			result.TokensPerSecond,
		) {

			speed := result.TokensPerSecond

			sample.DecodeTokensPerSecond = &speed
		}

	case errors.Is(
		resultErr, context.Canceled,
	):

		sample.State = "cancelled"
		t.counters.Cancelled++

	case errors.Is(
		resultErr, context.DeadlineExceeded,
	):

		sample.State = "timed_out"
		t.counters.TimedOut++

	default:

		sample.State = "failed"
		t.counters.Failed++
	}

	if t.history != nil {
		t.history.record(sample)
	}

	// No prompt, completion, tool arguments,
	// credentials or raw error message is retained.
	if len(t.recent) == inferenceAttemptRecentLimit {

		copy(t.recent, t.recent[1:])

		t.recent[len(t.recent)-1] = sample

	} else {

		t.recent = append(t.recent, sample)
	}
}

func (t *inferenceAttemptTracker) snapshot(
	now time.Time,
) *ipc.InferenceAttemptSnapshot {

	t.mu.Lock()
	defer t.mu.Unlock()

	result := &ipc.InferenceAttemptSnapshot{

		Scope: "worker_session_native_completion_attempts",

		MeasuredAt: now.UTC(),

		Counters: t.counters,

		ActiveCount: len(t.active),

		Active: make(
			[]ipc.InferenceAttemptSample,
			0,
			min(
				len(t.active),
				inferenceAttemptActiveLimit,
			),
		),

		Recent: make(
			[]ipc.InferenceAttemptSample,
			0,
			len(t.recent),
		),
	}

	ids := make(
		[]uint64, 0, len(t.active),
	)

	for id := range t.active {
		ids = append(ids, id)
	}

	sort.Slice(ids, func(i, j int) bool {
		return ids[i] > ids[j]
	})

	if len(ids) > inferenceAttemptActiveLimit {

		result.ActiveTruncated = true

		ids = ids[:inferenceAttemptActiveLimit]
	}

	for _, id := range ids {

		attempt := t.active[id]
		sample := attempt.sample

		sample.ElapsedMS = max(
			int64(0),
			now.Sub(attempt.started).Milliseconds(),
		)

		result.Active = append(
			result.Active, sample,
		)
	}

	if t.history != nil {

		result.History, result.Recent =
			t.history.snapshot(now)

		return result
	}

	// Return newest completed attempts first.
	for i := len(t.recent) - 1; i >= 0; i-- {

		result.Recent = append(
			result.Recent, t.recent[i],
		)
	}

	return result
}

type inferenceAttemptContextKey struct{}

func withInferenceAttempt(
	ctx context.Context,
	id uint64,
) context.Context {

	if id == 0 {
		return ctx
	}

	return context.WithValue(
		ctx,
		inferenceAttemptContextKey{},
		id,
	)
}

func observeInferenceOutput(
	ctx context.Context,
) {

	id, _ := ctx.Value(
		inferenceAttemptContextKey{},
	).(uint64)

	localInferenceAttempts.firstOutput(
		id, time.Now(),
	)
}
