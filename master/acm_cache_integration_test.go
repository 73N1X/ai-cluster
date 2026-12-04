package main

import (
	"ai-cluster/protocol"
	"context"
	"fmt"
	"reflect"
	"testing"
)

func TestACMCacheIdentityIsolation(t *testing.T) {

	previous := masterModelCatalog

	t.Cleanup(func() {
		masterModelCatalog = previous
	})

	masterModelCatalog = &protocol.ModelCatalog{
		Sequence: 10,
	}

	model := &protocol.ModelDistribution{
		ID:            "generic-model",
		ContextTokens: 32768,
	}

	original := acmTestRequest()

	ownerA := context.WithValue(
		context.Background(),
		acmOwnerContextKey{},
		"test-owner-a",
	)

	ownerB := context.WithValue(
		context.Background(),
		acmOwnerContextKey{},
		"test-owner-b",
	)

	key := func(
		ctx context.Context,
		request *protocol.InferenceRequest,
		compactor *protocol.ModelDistribution,
	) string {

		return acmSummaryCacheKey(
			ctx,
			model,
			compactor,
			request,
			1,
			3,
		)
	}

	initial := key(ownerA, original, model)

	if initial == "" {
		t.Fatal("valid cache identity unavailable")
	}

	if initial != key(ownerA, original, model) {
		t.Fatal("cache identity is not deterministic")
	}

	if initial == key(ownerB, original, model) {
		t.Fatal("cross-owner cache collision")
	}

	changed := *original

	changed.Messages = append(
		[]protocol.InferenceMessage(nil),
		original.Messages...,
	)

	changed.Messages[1].Content +=
		"Additional historical information."

	if initial == key(ownerA, &changed, model) {
		t.Fatal("modified history reused old cache key")
	}

	changed.Messages[1] = original.Messages[1]

	changed.Messages[0].Content +=
		"Additional system constraint."

	if initial == key(ownerA, &changed, model) {
		t.Fatal("modified system instructions reused key")
	}

	changed.Messages[0] = original.Messages[0]

	changed.Messages[5].Content +=
		"Continue with additional requirements."

	if initial != key(ownerA, &changed, model) {
		t.Fatal("recent history invalidated stable prefix")
	}

	differentCompactor := *model

	differentCompactor.ID = "another-model"

	if initial == key(
		ownerA, original, &differentCompactor,
	) {
		t.Fatal("compactor identity ignored")
	}

	masterModelCatalog = &protocol.ModelCatalog{
		Sequence: 11,
	}

	if initial == key(ownerA, original, model) {
		t.Fatal("catalog sequence ignored")
	}

	t.Log("API key isolation verified")
	t.Log("Historical mutation invalidation verified")
	t.Log("System instruction isolation verified")
	t.Log("Stable prefix reuse verified")
	t.Log("Compactor identity verified")
	t.Log("Catalog sequence isolation verified")
}

func TestACMEngineCacheReuse(t *testing.T) {

	isolateACMTestCache(t)

	previous := masterModelCatalog

	t.Cleanup(func() {
		masterModelCatalog = previous
	})

	masterModelCatalog = &protocol.ModelCatalog{
		Sequence: 100,
	}

	model := &protocol.ModelDistribution{
		ID:            "cache-integration-model",
		ContextTokens: 32768,
	}

	original := acmLargeTestRequest()

	ctx := context.WithValue(
		context.Background(),
		acmOwnerContextKey{},
		fmt.Sprintf("integration-owner-%p", t),
	)

	calls := 0

	runner := func(
		ctx context.Context,
		modelID string,
		request *protocol.InferenceRequest,
	) (*protocol.InferenceResult, error) {

		calls++

		return &protocol.InferenceResult{
			ModelID:         modelID,
			Text:            acmTestSummaryJSON,
			FinishReason:    "stop",
			PromptTokens:    12000,
			GeneratedTokens: 120,
		}, nil
	}

	first, firstMetrics, err :=
		compactACMRequest(
			ctx,
			original,
			model,
			model,
			runner,
		)

	if err != nil {
		t.Fatal(err)
	}

	if first == original ||
		firstMetrics.CacheHit ||
		calls == 0 {

		t.Fatal("first compaction did not execute")
	}

	initialCalls := calls

	second, secondMetrics, err :=
		compactACMRequest(
			ctx,
			original,
			model,
			model,
			runner,
		)

	if err != nil {
		t.Fatal(err)
	}

	if !secondMetrics.CacheHit ||
		calls != initialCalls {

		t.Fatal("cached summary did not prevent inference")
	}

	if secondMetrics.CompactorPromptTokens != 0 ||
		secondMetrics.CompactorGeneratedTokens != 0 {

		t.Fatal("cached inference tokens counted again")
	}

	if !reflect.DeepEqual(
		first.Messages,
		second.Messages,
	) {
		t.Fatal("cached reconstruction differs")
	}

	otherOwner := context.WithValue(
		context.Background(),
		acmOwnerContextKey{},
		fmt.Sprintf("other-integration-owner-%p", t),
	)

	_, thirdMetrics, err :=
		compactACMRequest(
			otherOwner,
			original,
			model,
			model,
			runner,
		)

	if err != nil {
		t.Fatal(err)
	}

	if thirdMetrics.CacheHit ||
		calls <= initialCalls {

		t.Fatal("summary reused across different owners")
	}

	t.Log("Actual engine cache reuse verified")
	t.Log("Repeated compactor inference avoided")
	t.Log("Cached token accounting verified")
	t.Log("Cross-owner reuse prevented")
}

func TestACMToolEngineCacheReuse(t *testing.T) {

	isolateACMTestCache(t)

	previous := masterModelCatalog

	t.Cleanup(func() {
		masterModelCatalog = previous
	})

	masterModelCatalog = &protocol.ModelCatalog{
		Sequence: 101,
	}

	model := &protocol.ModelDistribution{
		ID:            "tool-cache-integration-model",
		ContextTokens: 32768,
	}

	original := acmToolCompactionFixture()

	ctx := context.WithValue(
		context.Background(),
		acmOwnerContextKey{},
		fmt.Sprintf("tool-integration-owner-%p", t),
	)

	calls := 0

	runner := func(
		context.Context,
		string,
		*protocol.InferenceRequest,
	) (*protocol.InferenceResult, error) {

		calls++

		return &protocol.InferenceResult{
			ModelID:      model.ID,
			Text:         acmTestSummaryJSON,
			FinishReason: "stop",
		}, nil
	}

	first, firstMetrics, err :=
		compactACMToolResults(
			ctx,
			original,
			model,
			model,
			runner,
		)

	if err != nil {
		t.Fatal(err)
	}

	if firstMetrics.CompactedResults != 2 ||
		firstMetrics.CacheHits != 0 ||
		calls != 2 {

		t.Fatalf(
			"unexpected initial tool metrics: %+v",
			firstMetrics,
		)
	}

	second, secondMetrics, err :=
		compactACMToolResults(
			ctx,
			original,
			model,
			model,
			runner,
		)

	if err != nil {
		t.Fatal(err)
	}

	if secondMetrics.CompactedResults != 2 ||
		secondMetrics.CacheHits != 2 ||
		secondMetrics.CompactorCalls != 0 ||
		calls != 2 {

		t.Fatalf(
			"unexpected cached tool metrics: %+v",
			secondMetrics,
		)
	}

	if !reflect.DeepEqual(
		first.Messages,
		second.Messages,
	) {
		t.Fatal("cached tool reconstruction differs")
	}

	t.Log("Historical tool summaries reused")
	t.Log("Repeated GPU inference avoided")
	t.Log("Tool reconstruction remains identical")
}

// Isolate the global cache between integration tests.
// These tests must not use t.Parallel().
func isolateACMTestCache(t *testing.T) {

	t.Helper()

	acmCachedSummaries.mu.Lock()

	previousEntries := acmCachedSummaries.entries
	previousBytes := acmCachedSummaries.bytes

	acmCachedSummaries.entries = nil
	acmCachedSummaries.bytes = 0

	acmCachedSummaries.mu.Unlock()

	t.Cleanup(func() {

		acmCachedSummaries.mu.Lock()
		defer acmCachedSummaries.mu.Unlock()

		acmCachedSummaries.entries = previousEntries
		acmCachedSummaries.bytes = previousBytes
	})
}
