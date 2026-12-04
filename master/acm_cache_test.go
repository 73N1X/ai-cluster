package main

import (
	"ai-cluster/protocol"
	"context"
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestACMSummaryCacheLifecycle(t *testing.T) {

	var cache acmSummaryCache

	now := time.Now()

	cache.Put(
		"owner-a-history",
		acmTestSummaryJSON,
		now,
	)

	summary, found := cache.Get(
		"owner-a-history",
		now.Add(time.Second),
	)

	if !found ||
		summary != acmTestSummaryJSON {

		t.Fatal("cached summary not recovered")
	}

	if _, found := cache.Get(
		"owner-b-history",
		now,
	); found {

		t.Fatal("unexpected cache identity match")
	}

	if _, found := cache.Get(
		"owner-a-history",
		now.Add(acmCacheTTL),
	); found {

		t.Fatal("expired summary retained")
	}

	if cache.bytes != 0 {
		t.Fatal("cache byte accounting invalid")
	}

	cache.Put(
		"invalid",
		"not JSON",
		now,
	)

	if _, found := cache.Get(
		"invalid", now,
	); found {

		t.Fatal("invalid summary cached")
	}
}

func TestACMSummaryCacheCapacity(t *testing.T) {

	var cache acmSummaryCache

	now := time.Now()

	for i := 0; i < acmCacheMaxEntries+20; i++ {

		cache.Put(
			fmt.Sprintf("key-%d", i),
			acmTestSummaryJSON,
			now.Add(time.Duration(i)*time.Millisecond),
		)
	}

	if len(cache.entries) > acmCacheMaxEntries ||
		cache.bytes > acmCacheMaxBytes {

		t.Fatal("cache capacity exceeded")
	}

	if _, found := cache.Get(
		"key-0",
		now.Add(time.Second),
	); found {

		t.Fatal("oldest entry was not evicted")
	}

	latest := fmt.Sprintf(
		"key-%d",
		acmCacheMaxEntries+19,
	)

	if _, found := cache.Get(
		latest,
		now.Add(time.Second),
	); !found {

		t.Fatal("latest entry incorrectly evicted")
	}
}

func TestACMSummaryCacheConcurrentAccess(t *testing.T) {

	var cache acmSummaryCache

	var wg sync.WaitGroup

	for i := 0; i < 32; i++ {

		wg.Add(1)

		go func(id int) {

			defer wg.Done()

			key := fmt.Sprintf("key-%d", id)

			for n := 0; n < 20; n++ {

				now := time.Now()

				cache.Put(
					key,
					acmTestSummaryJSON,
					now,
				)

				cache.Get(key, now)
			}

		}(i)
	}

	wg.Wait()

	if len(cache.entries) != 32 {
		t.Fatal("unexpected concurrent cache state")
	}

	expected := 32 * len(acmTestSummaryJSON)

	if cache.bytes != expected {
		t.Fatal("concurrent byte accounting invalid")
	}
}

func TestACMCacheRequiresAuthenticatedOwner(t *testing.T) {

	model := &protocol.ModelDistribution{
		ID:            "generic-model",
		ContextTokens: 32768,
	}

	key := acmSummaryCacheKey(
		context.Background(),
		model,
		model,
		acmTestRequest(),
		1, 3,
	)

	if key != "" {
		t.Fatal("unauthenticated cache key generated")
	}
}

func TestACMSummaryCacheOutOfOrderTimestamps(t *testing.T) {

	var cache acmSummaryCache

	now := time.Now()

	older := now.Add(-time.Second)

	cache.Put(
		"newer-entry",
		acmTestSummaryJSON,
		now,
	)

	// Simulate an older goroutine acquiring
	// the mutex after a newer goroutine.

	cache.Put(
		"older-entry",
		acmTestSummaryJSON,
		older,
	)

	if len(cache.entries) != 2 {
		t.Fatal("out-of-order write removed valid entry")
	}

	if _, found := cache.Get(
		"newer-entry",
		older,
	); !found {

		t.Fatal("older access removed newer entry")
	}

	entry := cache.entries["newer-entry"]

	if !entry.LastUsedAt.Equal(now) {
		t.Fatal("LRU timestamp moved backwards")
	}

	cache.Put(
		"newer-entry",
		acmTestSummaryJSON,
		older,
	)

	entry = cache.entries["newer-entry"]

	if !entry.CreatedAt.Equal(now) {
		t.Fatal("older write replaced newer entry")
	}

	if cache.bytes != 2*len(acmTestSummaryJSON) {
		t.Fatal("cache byte accounting corrupted")
	}

	if _, found := cache.Get(
		"newer-entry",
		now.Add(acmCacheTTL),
	); found {

		t.Fatal("expired entry retained")
	}

	t.Log("Out-of-order timestamps handled")
	t.Log("Concurrent entries preserved")
	t.Log("LRU timestamps remain monotonic")
	t.Log("Stale writes rejected")
	t.Log("TTL expiration preserved")
}
