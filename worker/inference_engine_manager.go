package main

import (
	"ai-cluster/protocol"
	"context"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	persistentEngineIdleTimeout = 60 * time.Second
	persistentEngineMaxLifetime = 10 * time.Minute
)

type inferenceEngineKey struct {
	DataDir         string
	ModelID         string
	CatalogSequence uint64
	RuntimeID       string
	GPUUUID         string
	ContextTokens   int
}

func (k inferenceEngineKey) matches(
	other inferenceEngineKey,
) bool {
	return k.DataDir == other.DataDir &&
		k.ModelID == other.ModelID &&
		k.CatalogSequence == other.CatalogSequence &&
		k.RuntimeID == other.RuntimeID &&
		strings.EqualFold(k.GPUUUID, other.GPUUUID) &&
		k.ContextTokens == other.ContextTokens
}

type persistentInferenceEngine struct {
	slotDirectory string

	completedRequests uint64
	reusedRequests    uint64

	retired bool

	key inferenceEngineKey

	process *supervisedInferenceProcess
	client  *inferenceClient

	cancel context.CancelFunc

	createdAt time.Time
	lastUsed  time.Time

	gpu inferenceGPUSelection

	modelBufferBytes   uint64
	kvBufferBytes      uint64
	computeBufferBytes uint64

	startupMS int64
}

func (e *persistentInferenceEngine) alive() bool {
	if e == nil || e.retired || e.process == nil {
		return false
	}

	select {
	case <-e.process.Done():
		return false
	default:
		return true
	}
}

func (e *persistentInferenceEngine) cleanupSlotDirectory() error {
	if e.slotDirectory == "" {
		return nil
	}

	if err := os.RemoveAll(e.slotDirectory); err != nil {
		return fmt.Errorf(
			"inference slot directory cleanup: %w",
			err,
		)
	}

	e.slotDirectory = ""

	return nil
}

func (e *persistentInferenceEngine) close() error {
	if e == nil {
		return nil
	}

	e.retired = true

	if e.cancel != nil {
		e.cancel()
	}

	if e.client != nil {
		e.client.client.CloseIdleConnections()
	}

	if e.process == nil {
		return e.cleanupSlotDirectory()
	}

	e.process.Stop()

	timer := time.NewTimer(15 * time.Second)
	defer timer.Stop()

	select {
	case <-e.process.Done():

		if _, waitErr := e.process.Wait(); waitErr != nil {
			return fmt.Errorf(
				"persistent inference process cleanup: %w",
				waitErr,
			)
		}

		return e.cleanupSlotDirectory()

	case <-timer.C:
		return fmt.Errorf(
			"persistent inference process termination not confirmed",
		)
	}
}

type inferenceEngineManager struct {
	resourceID string

	root context.Context

	mu sync.Mutex

	engine *persistentInferenceEngine

	idleTimer  *time.Timer
	generation uint64
}

var residentInference inferenceEngineManager

func (m *inferenceEngineManager) invalidateTimerLocked() {
	m.generation++

	if m.idleTimer != nil {
		m.idleTimer.Stop()
		m.idleTimer = nil
	}
}

func (m *inferenceEngineManager) closeLocked() error {
	m.invalidateTimerLocked()

	if m.engine == nil {
		m.publishState(nil, "")
		return nil
	}

	m.publishState(
		m.engine,
		protocol.InferenceEngineClosing,
	)

	if err := m.engine.close(); err != nil {

		m.publishState(
			m.engine,
			protocol.InferenceEngineFailed,
		)

		// Keep ownership until termination is confirmed.
		return err
	}

	log.Printf(
		"Inference engine released: model=%s | GPU=%s",
		m.engine.key.ModelID,
		m.engine.key.GPUUUID,
	)

	m.engine = nil
	m.publishState(nil, "")

	return nil
}

func (m *inferenceEngineManager) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	return m.closeLocked()
}

func (m *inferenceEngineManager) reusableLocked(
	key inferenceEngineKey,
	now time.Time,
) bool {
	e := m.engine

	if e == nil || !e.alive() {
		return false
	}

	if !e.key.matches(key) {
		return false
	}

	return engineWithinLifetime(
		e.createdAt, e.lastUsed, now,
	)
}

func engineWithinLifetime(
	created, lastUsed, now time.Time,
) bool {
	if created.IsZero() ||
		lastUsed.IsZero() ||
		lastUsed.Before(created) ||
		now.Before(lastUsed) {

		return false
	}

	return now.Sub(created) < persistentEngineMaxLifetime &&
		now.Sub(lastUsed) < persistentEngineIdleTimeout
}

func (m *inferenceEngineManager) armIdleTimerLocked() {
	m.invalidateTimerLocked()

	if m.engine == nil {
		return
	}

	generation := m.generation

	remaining := time.Until(
		m.engine.createdAt.Add(persistentEngineMaxLifetime),
	)

	delay := persistentEngineIdleTimeout

	if remaining < delay {
		delay = remaining
	}

	if delay < 0 {
		delay = 0
	}

	m.idleTimer = time.AfterFunc(delay, func() {
		m.mu.Lock()
		defer m.mu.Unlock()

		if generation != m.generation {
			return
		}

		log.Print("Inference engine eviction: reason=idle_or_lifetime")

		if err := m.closeLocked(); err != nil {
			log.Printf("Inference idle cleanup: %v", err)
			return
		}

	})
}
