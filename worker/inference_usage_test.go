package main

import (
	"ai-cluster/protocol"
	"math"
	"sync"
	"testing"
	"time"
)

func TestLocalInferenceUsageAccounting(t *testing.T) {

	now := time.Now().UTC()

	ledger := inferenceUsageLedger{
		startedAt: now,
	}

	result := protocol.InferenceResult{
		ModelID:       "fixture-model",
		ContextTokens: 4096,

		PromptTokens:    100,
		GeneratedTokens: 50,

		PromptTokensPerSecond: 500,
		TokensPerSecond:       25,

		GenerationMS: 2000,
		DurationMS:   2200,
	}

	ledger.record(result, true, now)

	invalid := result
	invalid.GeneratedTokens = 5000
	ledger.record(invalid, false, now)

	invalid = result
	invalid.TokensPerSecond = math.NaN()
	ledger.record(invalid, false, now)

	if ledger.snapshot(now).RuntimeCompletions != 0 {

		t.Fatal("benchmark or invalid result counted")
	}

	var wg sync.WaitGroup

	for i := 0; i < 100; i++ {

		wg.Add(1)

		go func() {
			defer wg.Done()
			ledger.record(result, false, now)
		}()
	}

	wg.Wait()

	snapshot := ledger.snapshot(now)

	if snapshot.RuntimeCompletions != 100 ||
		snapshot.InputTokens != 10000 ||
		snapshot.OutputTokens != 5000 ||
		snapshot.TotalTokens != 15000 ||
		snapshot.RuntimeDurationMS != 220000 {

		t.Fatalf("invalid accounting: %+v", snapshot)
	}

	if len(snapshot.Recent) != inferenceUsageHistoryLimit {

		t.Fatal("history limit not respected")
	}

	if snapshot.Recent[0].Sequence != 77 ||
		snapshot.Recent[23].Sequence != 100 {

		t.Fatal("history ordering incorrect")
	}

	snapshot.Recent[0].ModelID = "changed"

	if ledger.snapshot(now).Recent[0].ModelID != "fixture-model" {

		t.Fatal("snapshot mutated internal ledger")
	}
}
