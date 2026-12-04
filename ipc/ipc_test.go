// Package ipc tests.
package ipc

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
)

// mockConn implements Conn for testing.
type mockConn struct {
	mu     sync.Mutex
	msgs   [][]byte
	closed bool
}

func (m *mockConn) Read() ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.msgs) == 0 {
		return nil, io.EOF
	}
	msg := m.msgs[0]
	m.msgs = m.msgs[1:]
	return msg, nil
}

func (m *mockConn) Write(data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return fmt.Errorf("connection closed")
	}
	m.msgs = append(m.msgs, append([]byte(nil), data...))
	return nil
}

func (m *mockConn) SetDeadline(t time.Time) error {
	return nil
}

func (m *mockConn) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true
	return nil
}

func (m *mockConn) RemoteAddr() string {
	return "mock"
}

func (m *mockConn) push(msg []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.msgs = append(m.msgs, msg)
}

// TestFrameValid tests that a valid message is framed correctly.
func TestFrameValid(t *testing.T) {
	msg := &Message{
		ID:      "test-1",
		Type:    "request",
		Method:  MethodGetProtocolInfo,
		Version: ProtocolVersion,
	}
	frame, err := Frame(msg)
	if err != nil {
		t.Fatalf("Frame() error: %v", err)
	}
	if len(frame) < FrameHeaderSize {
		t.Fatalf("frame too short: %d bytes", len(frame))
	}
	size := int(binaryBigEndianUint32(frame[:FrameHeaderSize]))
	if size != len(frame)-FrameHeaderSize {
		t.Fatalf("size mismatch: header=%d payload=%d", size, len(frame)-FrameHeaderSize)
	}
}

// TestFrameOversized tests that messages exceeding MaxMessageSize are rejected.
func TestFrameOversized(t *testing.T) {
	largeParams, err := json.Marshal(strings.Repeat("x", MaxMessageSize+1))
	if err != nil {
		t.Fatal(err)
	}
	msg := &Message{
		ID:      "test-2",
		Type:    "request",
		Method:  MethodGetProtocolInfo,
		Params:  largeParams,
		Version: ProtocolVersion,
	}
	_, err = Frame(msg)
	if err == nil {
		t.Fatal("expected error for oversized message")
	}
}

// TestReadFrameTruncated tests that truncated headers are rejected.
func TestReadFrameTruncated(t *testing.T) {
	conn := &mockConn{}
	conn.push([]byte{0x00, 0x00}) // incomplete header
	_, err := ReadFrame(func(n int) ([]byte, error) {
		conn.mu.Lock()
		defer conn.mu.Unlock()
		if len(conn.msgs) == 0 {
			return nil, io.EOF
		}
		msg := conn.msgs[0]
		conn.msgs = conn.msgs[1:]
		return msg, nil
	})
	if err == nil {
		t.Fatal("expected error for truncated header")
	}
}

// TestReadFrameOversized tests that frames advertising too-large payloads are rejected.
func TestReadFrameOversized(t *testing.T) {
	conn := &mockConn{}
	header := make([]byte, 4)
	binaryBigEndianPutUint32(header, MaxMessageSize+1)
	conn.push(header)
	_, err := ReadFrame(func(n int) ([]byte, error) {
		conn.mu.Lock()
		defer conn.mu.Unlock()
		if len(conn.msgs) == 0 {
			return nil, io.EOF
		}
		msg := conn.msgs[0]
		conn.msgs = conn.msgs[1:]
		return msg, nil
	})
	if err == nil {
		t.Fatal("expected error for oversized frame")
	}
}

// TestReadFrameJSONInvalid tests that invalid JSON payloads are rejected.
func TestReadFrameJSONInvalid(t *testing.T) {
	conn := &mockConn{}
	payload := []byte("not json")
	header := make([]byte, 4)
	binaryBigEndianPutUint32(header, uint32(len(payload)))
	conn.push(header)
	conn.push(payload)
	_, err := ReadFrame(func(n int) ([]byte, error) {
		conn.mu.Lock()
		defer conn.mu.Unlock()
		if len(conn.msgs) == 0 {
			return nil, io.EOF
		}
		msg := conn.msgs[0]
		conn.msgs = conn.msgs[1:]
		return msg, nil
	})
	if err == nil {
		t.Fatal("expected error for invalid JSON")
	}
}

// TestNewRequest validates request message creation.
func TestNewRequest(t *testing.T) {
	msg, err := NewRequest(MethodGetProtocolInfo, nil)
	if err != nil {
		t.Fatalf("NewRequest() error: %v", err)
	}
	if msg.Type != "request" {
		t.Fatalf("expected type 'request', got %s", msg.Type)
	}
	if msg.Method != MethodGetProtocolInfo {
		t.Fatalf("expected method %s, got %s", MethodGetProtocolInfo, msg.Method)
	}
	if msg.Version != ProtocolVersion {
		t.Fatalf("expected version %d, got %d", ProtocolVersion, msg.Version)
	}
	if msg.ID == "" {
		t.Fatal("expected non-empty ID")
	}
}

// TestNewResponse validates response message creation.
func TestNewResponse(t *testing.T) {
	result := map[string]string{"status": "ok"}
	msg, err := NewResponse("test-id", result)
	if err != nil {
		t.Fatalf("NewResponse() error: %v", err)
	}
	if msg.Type != "response" {
		t.Fatalf("expected type 'response', got %s", msg.Type)
	}
	if msg.ID != "test-id" {
		t.Fatalf("expected ID 'test-id', got %s", msg.ID)
	}
	if msg.Error != nil {
		t.Fatalf("expected no error, got %v", msg.Error)
	}
}

// TestNewErrorResponse validates error response creation.
func TestNewErrorResponse(t *testing.T) {
	msg := NewErrorResponse("test-id", ErrCodeMethodNotFound, "unknown method")
	if msg.Type != "response" {
		t.Fatalf("expected type 'response', got %s", msg.Type)
	}
	if msg.Error == nil {
		t.Fatal("expected error")
	}
	if msg.Error.Code != ErrCodeMethodNotFound {
		t.Fatalf("expected error code %d, got %d", ErrCodeMethodNotFound, msg.Error.Code)
	}
}

// TestValidateMethod validates method recognition.
func TestValidateMethod(t *testing.T) {
	validMethods := []string{
		MethodGetProtocolInfo,
		MethodGetWorkerVersion,
		MethodGetWorkerStatus,
		MethodGetConnectionStatus,
		MethodGetHardwareSnapshot,
	}
	for _, m := range validMethods {
		if !ValidateMethod(m) {
			t.Fatalf("%s should be valid", m)
		}
	}
	if ValidateMethod("ipc.unknown") {
		t.Fatal("ipc.unknown should not be valid")
	}
	if ValidateMethod("") {
		t.Fatal("empty method should not be valid")
	}
}

// TestSanitizationNoCredentials verifies no credential fields appear in DTOs.
func TestSanitizationNoCredentials(t *testing.T) {
	b, _ := json.Marshal(ProtocolInfo{
		ProtocolVersion: 1,
		WorkerVersion:   "0.8.8-dev",
		IPCVersion:      1,
		Channel:         "dev",
		Master:          "https://master.example.com",
	})
	var m map[string]any
	json.Unmarshal(b, &m)
	for _, key := range []string{"token", "credential", "secret", "password", "key", "invitation"} {
		if _, exists := m[key]; exists {
			t.Fatalf("DTO contains sensitive field: %s", key)
		}
	}
}

// Helper functions for binary encoding (avoid importing encoding/binary in tests).
func binaryBigEndianUint32(b []byte) uint32 {
	return uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
}

func binaryBigEndianPutUint32(b []byte, v uint32) {
	b[0] = byte(v >> 24)
	b[1] = byte(v >> 16)
	b[2] = byte(v >> 8)
	b[3] = byte(v)
}
