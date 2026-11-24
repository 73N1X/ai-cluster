package main

import (
	"ai-cluster/protocol"
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
)

type inferenceGPUManagerRegistry struct {
	mu sync.Mutex

	root context.Context

	managers map[string]*inferenceEngineManager

	closed bool
}

func newInferenceGPUManagerRegistry(
	ctx context.Context,
) *inferenceGPUManagerRegistry {

	return &inferenceGPUManagerRegistry{
		root: ctx,
		managers: make(
			map[string]*inferenceEngineManager,
		),
	}
}

func (r *inferenceGPUManagerRegistry) Manager(
	resourceID string,
) (*inferenceEngineManager, error) {

	if !protocol.ValidGPUResourceID(resourceID) {
		return nil, fmt.Errorf(
			"invalid physical GPU resource",
		)
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if r.closed ||
		r.root == nil ||
		r.root.Err() != nil {

		return nil, fmt.Errorf(
			"GPU manager registry unavailable",
		)
	}

	if manager, exists := r.managers[resourceID]; exists {

		return manager, nil
	}

	if len(r.managers) >=
		protocol.MaxGPUResourcesPerWorker {

		return nil, fmt.Errorf(
			"GPU resource limit reached",
		)
	}

	manager := &inferenceEngineManager{
		resourceID: resourceID,
		root:       r.root,
	}

	r.managers[resourceID] = manager

	return manager, nil
}

func (r *inferenceGPUManagerRegistry) Snapshot() []*inferenceEngineManager {

	r.mu.Lock()
	defer r.mu.Unlock()

	keys := make(
		[]string, 0, len(r.managers),
	)

	for key := range r.managers {
		keys = append(keys, key)
	}

	sort.Strings(keys)

	managers := make(
		[]*inferenceEngineManager,
		0,
		len(keys),
	)

	for _, key := range keys {
		managers = append(
			managers,
			r.managers[key],
		)
	}

	return managers
}

// Drain requires exclusive maintenance ownership.
// No new inference execution may begin during this operation.
func (r *inferenceGPUManagerRegistry) Drain() error {

	var failures []error

	for _, manager := range r.Snapshot() {

		if err := manager.Close(); err != nil {
			failures = append(failures, err)
		}
	}

	return errors.Join(failures...)
}

func (r *inferenceGPUManagerRegistry) Close() error {

	r.mu.Lock()
	r.closed = true
	r.mu.Unlock()

	return r.Drain()
}
