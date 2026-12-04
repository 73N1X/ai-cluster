package main

import (
	"ai-cluster/protocol"
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

const (
	inferenceACKTimeout = 10 * time.Second
	inferenceACKWindow  = 16
)

type workerInferenceStream struct {
	conn            *websocket.Conn
	cancel          context.CancelFunc
	acknowledgments chan uint64
}

var workerInferenceStreams = struct {
	sync.Mutex
	sessions map[string]*workerInferenceStream
}{
	sessions: make(map[string]*workerInferenceStream),
}

func beginWorkerInferenceStream(
	parent context.Context,
	jobID string,
) (context.Context, func(), error) {

	workerControlTransport.RLock()
	defer workerControlTransport.RUnlock()

	conn := workerControlTransport.conn

	if conn == nil {
		return parent, func() {},
			fmt.Errorf("inference control unavailable")
	}

	workerInferenceStreams.Lock()
	defer workerInferenceStreams.Unlock()

	if _, exists := workerInferenceStreams.sessions[jobID]; exists {
		return parent, func() {},
			fmt.Errorf("inference stream already active")
	}

	ctx, cancel := context.WithCancel(parent)

	session := &workerInferenceStream{
		conn:            conn,
		cancel:          cancel,
		acknowledgments: make(chan uint64, inferenceACKWindow),
	}

	workerInferenceStreams.sessions[jobID] = session

	cleanup := func() {
		cancel()

		workerInferenceStreams.Lock()
		defer workerInferenceStreams.Unlock()

		if workerInferenceStreams.sessions[jobID] == session {
			delete(workerInferenceStreams.sessions, jobID)
		}
	}

	var sequence uint64
	var acknowledged uint64

	waitACK := func() error {
		ackCtx, stop := context.WithTimeout(
			ctx, inferenceACKTimeout,
		)
		defer stop()

		select {
		case <-ackCtx.Done():
			return fmt.Errorf(
				"inference acknowledgment interrupted: %w",
				ackCtx.Err(),
			)

		case received := <-session.acknowledgments:
			if received != acknowledged+1 ||
				received > sequence {

				cancel()

				return fmt.Errorf(
					"invalid inference acknowledgment",
				)
			}

			acknowledged = received

			return ctx.Err()
		}
	}

	sendDelta := func(
		content string,
		calls []protocol.InferenceToolCallDelta,
	) error {

		if err := ctx.Err(); err != nil {
			return err
		}

		for sequence-acknowledged >= inferenceACKWindow {
			if err := waitACK(); err != nil {
				return err
			}
		}

		sequence++

		delta := &protocol.InferenceStreamDelta{
			JobID:     jobID,
			Sequence:  sequence,
			Content:   content,
			ToolCalls: calls,
		}

		if err := protocol.ValidateInferenceStreamDelta(delta); err != nil {
			return err
		}

		if err := ctx.Err(); err != nil {
			return err
		}

		// A job cancellation must not interrupt an unrelated
		// shared WebSocket write.
		writeCtx, stop := context.WithTimeout(
			context.Background(), inferenceACKTimeout,
		)
		defer stop()

		if err := wsjson.Write(
			writeCtx,
			conn,
			protocol.ControlEvent{
				Type:  protocol.ControlInferenceDelta,
				Delta: delta,
			},
		); err != nil {
			cancel()
			return err
		}

		return ctx.Err()
	}

	sink := inferenceDeltaSink(func(content string) error {
		return sendDelta(content, nil)
	})

	toolSink := inferenceToolDeltaSink(
		func(calls []protocol.InferenceToolCallDelta) error {
			return sendDelta("", calls)
		},
	)

	finalize := func() error {
		for acknowledged < sequence {
			if err := waitACK(); err != nil {
				return err
			}
		}

		return ctx.Err()
	}

	streamCtx := withInferenceDeltaSink(ctx, sink)

	streamCtx = context.WithValue(
		streamCtx,
		inferenceToolDeltaContextKey{},
		toolSink,
	)

	streamCtx = context.WithValue(
		streamCtx,
		inferenceStreamFinalizerKey{},
		finalize,
	)

	return streamCtx, cleanup, nil
}

type inferenceStreamFinalizerKey struct{}

func finalizeWorkerInferenceStream(
	ctx context.Context,
) error {

	finalize, ok := ctx.Value(
		inferenceStreamFinalizerKey{},
	).(func() error)

	if !ok {
		return ctx.Err()
	}

	return finalize()
}

func handleInferenceControlEvent(
	conn *websocket.Conn,
	event protocol.ControlEvent,
) bool {

	switch event.Type {
	case protocol.ControlInferenceAck,
		protocol.ControlInferenceCancel:

	default:
		return false
	}

	if event.Inference == nil {
		return true
	}

	if event.Type == protocol.ControlInferenceCancel {

		// Accept cancellation only from the current
		// authenticated control connection.
		workerControlTransport.RLock()

		current := workerControlTransport.conn == conn &&
			conn != nil

		if current {
			activeBenchmarkCancellations.Cancel(
				event.Inference.JobID,
			)
		}

		workerControlTransport.RUnlock()
	}

	workerInferenceStreams.Lock()
	defer workerInferenceStreams.Unlock()

	session := workerInferenceStreams.sessions[event.Inference.JobID]

	if session == nil || session.conn != conn {
		return true
	}

	if event.Type == protocol.ControlInferenceCancel {
		session.cancel()
		return true
	}

	select {
	case session.acknowledgments <- event.Inference.Sequence:
	default:
		session.cancel()
	}

	return true
}

func cancelDisconnectedInferenceStreams(
	conn *websocket.Conn,
) {
	workerInferenceStreams.Lock()
	defer workerInferenceStreams.Unlock()

	for _, session := range workerInferenceStreams.sessions {
		if session.conn == conn {
			session.cancel()
		}
	}
}
