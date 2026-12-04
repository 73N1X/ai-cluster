package main

import (
	"context"
	"fmt"
	"sync"
)

type inferenceCancellationEntry struct {
	cancel context.CancelFunc
}

type inferenceCancellationRegistry struct {
	mu     sync.Mutex
	active map[string]*inferenceCancellationEntry
}

var activeBenchmarkCancellations inferenceCancellationRegistry

func (r *inferenceCancellationRegistry) Register(
	jobID string,
	cancel context.CancelFunc,
) (func(), error) {

	r.mu.Lock()
	defer r.mu.Unlock()

	if jobID == "" || cancel == nil {
		return nil, fmt.Errorf("invalid cancellation registration")
	}

	if _, exists := r.active[jobID]; exists {
		return nil, fmt.Errorf("inference cancellation already registered")
	}

	if r.active == nil {
		r.active = make(
			map[string]*inferenceCancellationEntry,
		)
	}

	entry := &inferenceCancellationEntry{
		cancel: cancel,
	}

	r.active[jobID] = entry

	return func() {

		r.mu.Lock()
		defer r.mu.Unlock()

		if r.active[jobID] == entry {
			delete(r.active, jobID)
		}

	}, nil
}

func (r *inferenceCancellationRegistry) Cancel(
	jobID string,
) bool {

	r.mu.Lock()
	defer r.mu.Unlock()

	entry := r.active[jobID]

	if entry == nil {
		return false
	}

	entry.cancel()

	return true
}
