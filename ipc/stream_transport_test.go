package ipc

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"testing"
	"time"
)

func TestStreamTransportRoundTrip(t *testing.T) {
	a, b := net.Pipe()

	client := wrapStreamConn(a)
	server := wrapStreamConn(b)

	defer client.Close()
	defer server.Close()

	deadline := time.Now().Add(2 * time.Second)

	if err := client.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}

	if err := server.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}

	request, err := NewRequest(
		MethodGetWorkerVersion,
		nil,
	)

	if err != nil {
		t.Fatal(err)
	}

	frame, err := Frame(request)

	if err != nil {
		t.Fatal(err)
	}

	written := make(chan error, 1)

	go func() {
		written <- client.Write(frame)
	}()

	raw, err := server.Read()

	if err != nil {
		t.Fatal(err)
	}

	if err := <-written; err != nil {
		t.Fatal(err)
	}

	var decoded Message

	if err := json.Unmarshal(
		raw,
		&decoded,
	); err != nil {
		t.Fatal(err)
	}

	if decoded.ID != request.ID ||
		decoded.Method != request.Method {

		t.Fatal("framed message changed")
	}
}

func TestStreamTransportFragmentedFrame(t *testing.T) {
	a, b := net.Pipe()

	defer a.Close()

	conn := wrapStreamConn(b)

	defer conn.Close()

	_ = conn.SetDeadline(
		time.Now().Add(2 * time.Second),
	)

	msg, err := NewRequest(
		MethodGetProtocolInfo,
		nil,
	)

	if err != nil {
		t.Fatal(err)
	}

	frame, err := Frame(msg)

	if err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)

	go func() {
		for i := range frame {
			if _, err := a.Write(
				frame[i : i+1],
			); err != nil {
				done <- err
				return
			}
		}

		done <- nil
	}()

	raw, err := conn.Read()

	if err != nil {
		t.Fatal(err)
	}

	if err := <-done; err != nil {
		t.Fatal(err)
	}

	var decoded Message

	if err := json.Unmarshal(
		raw,
		&decoded,
	); err != nil {
		t.Fatal(err)
	}

	if decoded.ID != msg.ID {
		t.Fatal("fragmented frame was corrupted")
	}
}

func TestStreamTransportOversizedFrame(t *testing.T) {
	a, b := net.Pipe()

	defer a.Close()

	conn := wrapStreamConn(b)

	defer conn.Close()

	_ = conn.SetDeadline(
		time.Now().Add(2 * time.Second),
	)

	var header [4]byte

	binary.BigEndian.PutUint32(
		header[:],
		MaxMessageSize+1,
	)

	go func() {
		_, _ = a.Write(header[:])
	}()

	if _, err := conn.Read(); err == nil {
		t.Fatal("oversized frame accepted")
	}
}

func TestStreamTransportReadDeadline(t *testing.T) {
	a, b := net.Pipe()

	defer a.Close()

	conn := wrapStreamConn(b)

	defer conn.Close()

	if err := conn.SetDeadline(
		time.Now().Add(50 * time.Millisecond),
	); err != nil {
		t.Fatal(err)
	}

	if _, err := conn.Read(); !errors.Is(
		err,
		os.ErrDeadlineExceeded,
	) {
		t.Fatalf("expected timeout, got %v", err)
	}
}

func TestStreamTransportCloseUnblocksRead(t *testing.T) {
	a, b := net.Pipe()

	defer a.Close()

	conn := wrapStreamConn(b)

	done := make(chan error, 1)

	go func() {
		_, err := conn.Read()
		done <- err
	}()

	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("read succeeded after close")
		}

	case <-time.After(2 * time.Second):
		t.Fatal("close did not unblock read")
	}

	if err := conn.Close(); err != nil {
		t.Fatal("repeated close failed")
	}
}

func TestStreamTransportTruncatedPayload(t *testing.T) {
	a, b := net.Pipe()

	conn := wrapStreamConn(b)

	defer conn.Close()

	_ = conn.SetDeadline(
		time.Now().Add(2 * time.Second),
	)

	go func() {
		defer a.Close()

		_, _ = a.Write([]byte{
			0, 0, 0, 10,
			1, 2, 3,
		})
	}()

	_, err := conn.Read()

	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("unexpected read result: %v", err)
	}
}
