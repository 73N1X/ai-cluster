package main

import (
	"ai-cluster/ipc"
	"ai-cluster/protocol"
	"sync"
	"time"
)

const inferenceUsageHistoryLimit = 24

type inferenceUsageLedger struct {
	persistence usagePersistence
	mu          sync.RWMutex

	startedAt time.Time

	completions  uint64
	inputTokens  uint64
	outputTokens uint64
	durationMS   uint64

	recent []ipc.InferenceUsageSample
}

var localInferenceUsage = inferenceUsageLedger{
	startedAt: time.Now().UTC(),
}

func (l *inferenceUsageLedger) record(
	result protocol.InferenceResult,
	benchmark bool,
	now time.Time,
) {

	if benchmark ||
		result.PromptTokens <= 0 ||
		result.GeneratedTokens <= 0 ||
		result.ContextTokens <= 0 ||
		result.ContextTokens > protocol.MaxInferenceContext ||
		result.PromptTokens > result.ContextTokens ||
		result.GeneratedTokens > result.ContextTokens-result.PromptTokens ||
		result.GenerationMS < 0 ||
		result.DurationMS < 0 ||
		!validInferenceMetric(result.PromptTokensPerSecond) ||
		!validInferenceMetric(result.TokensPerSecond) {

		return
	}

	modelID := result.ModelID

	if len(modelID) > 256 {
		modelID = ""
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	l.completions++
	l.inputTokens += uint64(result.PromptTokens)
	l.outputTokens += uint64(result.GeneratedTokens)
	l.durationMS += uint64(result.DurationMS)

	sample := ipc.InferenceUsageSample{
		Sequence:    l.completions,
		CompletedAt: now.UTC(),

		ModelID: modelID,

		InputTokens:  uint64(result.PromptTokens),
		OutputTokens: uint64(result.GeneratedTokens),

		PrefillTokensPerSecond: result.PromptTokensPerSecond,
		DecodeTokensPerSecond:  result.TokensPerSecond,

		GenerationMS:      result.GenerationMS,
		RuntimeDurationMS: result.DurationMS,

		ContextTokens: result.ContextTokens,
	}

	if len(l.recent) >= inferenceUsageHistoryLimit {

		copy(l.recent, l.recent[1:])

		l.recent[len(l.recent)-1] = sample

	} else {

		l.recent = append(l.recent, sample)
	}
}

func (l *inferenceUsageLedger) snapshot(
	now time.Time,
) *ipc.InferenceUsageSnapshot {

	l.mu.RLock()
	defer l.mu.RUnlock()

	snapshot := &ipc.InferenceUsageSnapshot{
		Scope: "worker_session_validated_runtime_results",

		StartedAt:  l.startedAt,
		MeasuredAt: now.UTC(),

		RuntimeCompletions: l.completions,

		InputTokens:  l.inputTokens,
		OutputTokens: l.outputTokens,
		TotalTokens:  l.inputTokens + l.outputTokens,

		RuntimeDurationMS: l.durationMS,

		Recent: append(
			[]ipc.InferenceUsageSample(nil),
			l.recent...,
		),
	}
	l.attachPersistenceLocked(snapshot)
	snapshot.Attempts = localInferenceAttempts.snapshot(now)
	return snapshot
}
