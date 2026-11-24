package main

import (
	"ai-cluster/protocol"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func TestInferenceSlidingWindow(t *testing.T) {
	testInferenceSlidingWindow(t, "")
}

func TestInferenceSlidingWindowInvalidACK(t *testing.T) {
	testInferenceSlidingWindow(t, "invalid_ack")
}

func TestInferenceSlidingWindowCancellation(t *testing.T) {
	testInferenceSlidingWindow(t, "cancel")
}

func TestInferenceSlidingWindowTimeout(t *testing.T) {
	testInferenceSlidingWindow(t, "timeout")
}

func testInferenceSlidingWindow(
	t *testing.T,
	mode string,
) {
	ctx, cancel := context.WithTimeout(
		context.Background(), 15*time.Second,
	)
	defer cancel()

	connections := make(chan *websocket.Conn, 1)

	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			conn, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}

			defer conn.CloseNow()

			connections <- conn
			<-ctx.Done()
		},
	))
	defer server.Close()
	defer cancel()

	client, _, err := websocket.Dial(
		ctx,
		"ws"+strings.TrimPrefix(server.URL, "http"),
		nil,
	)

	if err != nil {
		t.Fatal(err)
	}

	defer client.CloseNow()

	var peer *websocket.Conn

	select {
	case peer = <-connections:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}

	workerControlTransport.Lock()
	previous := workerControlTransport.conn
	workerControlTransport.conn = client
	workerControlTransport.Unlock()

	defer func() {
		workerControlTransport.Lock()
		workerControlTransport.conn = previous
		workerControlTransport.Unlock()
	}()

	jobID := strings.Repeat("a", 64)

	streamCtx, cleanup, err :=
		beginWorkerInferenceStream(ctx, jobID)

	if err != nil {
		t.Fatal(err)
	}

	defer cleanup()

	send := func(sequence uint64) {
		t.Helper()

		var event protocol.ControlEvent

		if err := wsjson.Read(ctx, peer, &event); err != nil {
			t.Fatal(err)
		}

		if event.Delta == nil ||
			event.Delta.Sequence != sequence {
			t.Fatal("Unexpected delta sequence")
		}
	}

	ack := func(sequence uint64) {
		handleInferenceControlEvent(
			client,
			protocol.ControlEvent{
				Type: protocol.ControlInferenceAck,
				Inference: &protocol.InferenceStreamControl{
					JobID:    jobID,
					Sequence: sequence,
				},
			},
		)
	}

	native := `data: {"choices":[{"index":0,"delta":{"content":"x"},"finish_reason":null}]}`

	input := strings.Repeat(
		native+"\n\n",
		inferenceACKWindow+1,
	)

	input += `data: {"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}

data: {"choices":[],"usage":{"prompt_tokens":10,"completion_tokens":17,"total_tokens":27},"timings":{"prompt_ms":10,"predicted_ms":100,"prompt_per_second":1000,"predicted_per_second":170}}

data: [DONE]

`

	// Retrieve the same sink used by the native inference client.
	sink, ok := streamCtx.Value(
		inferenceDeltaContextKey{},
	).(inferenceDeltaSink)

	if !ok {
		t.Fatal("Missing inference delta sink")
	}

	finished := make(chan error, 1)

	go func() {
		_, err := readNativeInferenceStream(
			streamCtx,
			strings.NewReader(input),
			sink,
		)

		if err == nil {
			err = finalizeWorkerInferenceStream(
				streamCtx,
			)
		}

		finished <- err
	}()

	for i := 1; i <= inferenceACKWindow; i++ {
		send(uint64(i))
	}

	t.Log("Full transmission window delivered without ACK")

	select {
	case err := <-finished:
		t.Fatalf("Premature completion: %v", err)
	default:
	}

	switch mode {
	case "invalid_ack":
		ack(2)

	case "cancel":
		handleInferenceControlEvent(
			client,
			protocol.ControlEvent{
				Type: protocol.ControlInferenceCancel,
				Inference: &protocol.InferenceStreamControl{
					JobID: jobID,
				},
			},
		)
	}

	if mode != "" {
		select {
		case err := <-finished:
			if err == nil {
				t.Fatal("Invalid stream completed successfully")
			}

			if mode == "timeout" &&
				!strings.Contains(err.Error(), "deadline exceeded") {
				t.Fatalf("Unexpected timeout error: %v", err)
			}

			t.Log("Stream correctly interrupted:", err)

		case <-ctx.Done():
			t.Fatal("Stream interruption was not propagated")
		}

		if mode != "timeout" && streamCtx.Err() == nil {
			t.Fatal("Inference context was not cancelled")
		}

		return
	}

	ack(1)

	send(uint64(inferenceACKWindow + 1))

	for i := 2; i <= inferenceACKWindow; i++ {
		ack(uint64(i))
	}

	select {
	case err := <-finished:
		t.Fatalf("Final ACK barrier bypassed: %v", err)
	case <-time.After(50 * time.Millisecond):
	}

	ack(uint64(inferenceACKWindow + 1))

	select {
	case err := <-finished:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("Final ACK did not release stream")
	}

	t.Log("Sliding window and final ACK barrier verified")
}
