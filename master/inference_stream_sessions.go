package main

import (
	"ai-cluster/protocol"
	"context"
	"fmt"
	"sync"
)

const (
	maxActiveInferenceStreams = 128
	inferenceStreamBufferSize = 32
)

type inferenceStreamSession struct {
	mu sync.Mutex

	workerID          string
	sequence          uint64
	receivedBytes     int
	receivedToolBytes int

	closed bool
	done   chan struct{}
	deltas chan protocol.InferenceStreamDelta
}

var inferenceStreamSessions = struct {
	sync.RWMutex
	sessions map[string]*inferenceStreamSession
}{
	sessions: make(map[string]*inferenceStreamSession),
}

func registerInferenceStream(
	jobID, workerID string,
) (*inferenceStreamSession, error) {

	inferenceStreamSessions.Lock()
	defer inferenceStreamSessions.Unlock()

	if len(inferenceStreamSessions.sessions) >=
		maxActiveInferenceStreams {

		return nil, fmt.Errorf("stream capacity exhausted")
	}

	if _, exists := inferenceStreamSessions.sessions[jobID]; exists {
		return nil, fmt.Errorf("stream already registered")
	}

	session := &inferenceStreamSession{
		workerID: workerID,
		done:     make(chan struct{}),
		deltas: make(
			chan protocol.InferenceStreamDelta,
			inferenceStreamBufferSize,
		),
	}

	inferenceStreamSessions.sessions[jobID] = session

	return session, nil
}

func findInferenceStream(
	jobID string,
) *inferenceStreamSession {

	inferenceStreamSessions.RLock()
	defer inferenceStreamSessions.RUnlock()

	return inferenceStreamSessions.sessions[jobID]
}

func unregisterInferenceStream(
	jobID string,
	session *inferenceStreamSession,
) {

	inferenceStreamSessions.Lock()

	if inferenceStreamSessions.sessions[jobID] == session {
		delete(inferenceStreamSessions.sessions, jobID)
	}

	inferenceStreamSessions.Unlock()

	session.mu.Lock()
	defer session.mu.Unlock()

	if !session.closed {
		session.closed = true
		close(session.done)
	}
}

func (s *inferenceStreamSession) accept(
	ctx context.Context,
	workerID string,
	delta protocol.InferenceStreamDelta,
) error {

	if err := ctx.Err(); err != nil {
		return err
	}

	if err := protocol.ValidateInferenceStreamDelta(&delta); err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return fmt.Errorf("stream closed")
	}

	if workerID != s.workerID {
		return fmt.Errorf("unauthorized stream worker")
	}

	if delta.Sequence != s.sequence+1 {
		return fmt.Errorf("invalid stream sequence")
	}

	toolBytes := 0

	for _, call := range delta.ToolCalls {
		toolBytes += len(call.Function.Arguments)
	}

	if s.receivedToolBytes+toolBytes >
		protocol.MaxInferenceToolsBytes {

		return fmt.Errorf("stream tool output limit exceeded")
	}

	if s.receivedBytes+len(delta.Content) >
		protocol.MaxInferenceOutputBytes {

		return fmt.Errorf("stream output limit exceeded")
	}

	select {
	case s.deltas <- delta:
		s.sequence = delta.Sequence
		s.receivedBytes += len(delta.Content)
		s.receivedToolBytes += toolBytes
		return nil

	default:
		return fmt.Errorf("stream consumer too slow")
	}
}
