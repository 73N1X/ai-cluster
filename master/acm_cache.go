package main

import (
	"ai-cluster/protocol"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sync"
	"time"
)

const (
	acmCacheTTL = 30 * time.Minute

	acmCacheMaxEntries = 512
	acmCacheMaxBytes   = 8 * 1024 * 1024

	acmCachePolicyVersion = 5
)

type acmOwnerContextKey struct{}

type acmCacheEntry struct {
	Summary string

	CreatedAt  time.Time
	LastUsedAt time.Time
}

type acmSummaryCache struct {
	mu sync.Mutex

	entries map[string]acmCacheEntry

	bytes int
}

var acmCachedSummaries acmSummaryCache

func acmSummaryCacheKey(
	ctx context.Context,
	model *protocol.ModelDistribution,
	compactor *protocol.ModelDistribution,
	request *protocol.InferenceRequest,
	start, end int,
) string {

	owner, ok := ctx.Value(
		acmOwnerContextKey{},
	).(string)

	if !ok ||
		owner == "" ||
		model == nil ||
		compactor == nil ||
		request == nil ||
		masterModelCatalog == nil ||
		start < 0 ||
		end <= start ||
		end > len(request.Messages) {

		return ""
	}

	// Include preceding instructions and history.
	// Never include a raw API credential.

	identity := struct {
		Policy int `json:"policy"`

		Owner string `json:"owner"`

		CatalogSequence uint64 `json:"catalog_sequence"`

		Model     string `json:"model"`
		Compactor string `json:"compactor"`

		Start int `json:"start"`
		End   int `json:"end"`

		Prefix []protocol.InferenceMessage `json:"prefix"`

		Tools []protocol.InferenceTool `json:"tools"`

		ToolChoice string `json:"tool_choice"`

		ParallelToolCalls *bool `json:"parallel_tool_calls"`
	}{
		Policy: acmCachePolicyVersion,

		Owner: owner,

		CatalogSequence: masterModelCatalog.Sequence,

		Model:     model.ID,
		Compactor: compactor.ID,

		Start: start,
		End:   end,

		Prefix: request.Messages[:end],

		Tools: request.Tools,

		ToolChoice: request.ToolChoice,

		ParallelToolCalls: request.ParallelToolCalls,
	}

	raw, err := json.Marshal(identity)

	if err != nil {
		return ""
	}

	digest := sha256.Sum256(raw)

	return hex.EncodeToString(digest[:])
}

func (c *acmSummaryCache) removeLocked(
	key string,
) {

	entry, exists := c.entries[key]

	if !exists {
		return
	}

	c.bytes -= len(entry.Summary)

	delete(c.entries, key)
}

func (c *acmSummaryCache) pruneLocked(
	now time.Time,
) {

	for key, entry := range c.entries {

		if now.Sub(entry.CreatedAt) >= acmCacheTTL {

			c.removeLocked(key)
		}
	}
}

func (c *acmSummaryCache) Get(
	key string,
	now time.Time,
) (string, bool) {

	if key == "" {
		return "", false
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	c.pruneLocked(now)

	entry, exists := c.entries[key]

	if !exists {
		return "", false
	}

	if now.After(entry.LastUsedAt) {
		entry.LastUsedAt = now
	}

	c.entries[key] = entry

	return entry.Summary, true
}

func (c *acmSummaryCache) Put(
	key string,
	summary string,
	now time.Time,
) {

	if key == "" ||
		len(summary) == 0 ||
		len(summary) > acmSummaryMaxBytes {

		return
	}

	if _, err := decodeACMSummary(summary); err != nil {
		return
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if c.entries == nil {

		c.entries = make(
			map[string]acmCacheEntry,
		)
	}

	c.pruneLocked(now)

	if existing, exists := c.entries[key]; exists &&
		now.Before(existing.CreatedAt) {

		return
	}

	c.removeLocked(key)

	for len(c.entries) >= acmCacheMaxEntries ||
		c.bytes+len(summary) > acmCacheMaxBytes {

		oldestKey := ""

		var oldest time.Time

		for candidate, entry := range c.entries {

			if oldestKey == "" ||
				entry.LastUsedAt.Before(oldest) {

				oldestKey = candidate

				oldest = entry.LastUsedAt
			}
		}

		if oldestKey == "" {
			return
		}

		c.removeLocked(oldestKey)
	}

	c.entries[key] = acmCacheEntry{
		Summary: summary,

		CreatedAt:  now,
		LastUsedAt: now,
	}

	c.bytes += len(summary)
}
