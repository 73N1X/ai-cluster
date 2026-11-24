package main

import (
	"ai-cluster/protocol"
	"context"
	"fmt"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func handleWorkerControlEvent(
	ctx context.Context,
	workerID string,
	conn *websocket.Conn,
	event protocol.ControlEvent,
) error {

	if event.Type != protocol.ControlInferenceDelta ||
		event.Delta == nil {

		return fmt.Errorf("unsupported worker control event")
	}

	delta := event.Delta

	if err := protocol.ValidateInferenceStreamDelta(delta); err != nil {
		return err
	}

	session := findInferenceStream(delta.JobID)

	if session == nil {
		return sendInferenceStreamControl(
			ctx, conn,
			protocol.ControlInferenceCancel,
			delta.JobID, 0,
		)
	}

	if session.workerID != workerID {
		return fmt.Errorf("unauthorized inference stream")
	}

	var authorized int

	err := db.QueryRowContext(ctx, `
        SELECT 1 FROM jobs
        WHERE id = ?
        AND worker_id = ?
        AND type = ?
        AND status = ?
        AND cancel_requested = 0
        AND expires_at > ?
    `,
		delta.JobID,
		workerID,
		protocol.JobInference,
		protocol.JobRunning,
		time.Now().Unix(),
	).Scan(&authorized)

	if err != nil || authorized != 1 {
		return sendInferenceStreamControl(
			ctx, conn,
			protocol.ControlInferenceCancel,
			delta.JobID, 0,
		)
	}

	if err := session.accept(
		ctx, workerID, *delta,
	); err != nil {

		unregisterInferenceStream(delta.JobID, session)

		return sendInferenceStreamControl(
			ctx, conn,
			protocol.ControlInferenceCancel,
			delta.JobID, 0,
		)
	}

	return sendInferenceStreamControl(
		ctx, conn,
		protocol.ControlInferenceAck,
		delta.JobID,
		delta.Sequence,
	)
}

func sendInferenceStreamControl(
	ctx context.Context,
	conn *websocket.Conn,
	eventType, jobID string,
	sequence uint64,
) error {

	writeCtx, cancel := context.WithTimeout(
		ctx, 5*time.Second,
	)
	defer cancel()

	return wsjson.Write(
		writeCtx,
		conn,
		protocol.ControlEvent{
			Type: eventType,

			Inference: &protocol.InferenceStreamControl{
				JobID:    jobID,
				Sequence: sequence,
			},
		},
	)
}
