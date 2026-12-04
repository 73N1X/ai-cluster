package ipc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type testHandler struct{ calls atomic.Int32 }

func (h *testHandler) Handle(_ context.Context, method string, _ json.RawMessage) (any, *Error) {
	h.calls.Add(1)
	return map[string]string{"method": method}, nil
}
func testSession(t *testing.T) (*Server, *testHandler, []byte, func([]byte) *Client) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	key := bytes.Repeat([]byte{0x42}, 32)
	h := &testHandler{}
	s, err := NewServer(&streamTransport{listener: listener}, h, key)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Start(ctx) }()
	t.Cleanup(func() {
		cancel()
		_ = s.Close()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Error("server shutdown blocked")
		}
	})
	dial := func(k []byte) *Client {
		t.Helper()
		c, e := net.DialTimeout("tcp", listener.Addr().String(), time.Second)
		if e != nil {
			t.Fatal(e)
		}
		cl, e := NewClient(wrapStreamConn(c), k)
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { _ = cl.Close() })
		return cl
	}
	return s, h, key, dial
}
func TestSessionAuthenticatedCalls(t *testing.T) {
	_, h, key, dial := testSession(t)
	c := dial(key)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	for _, m := range []string{MethodGetProtocolInfo, MethodGetWorkerStatus, MethodGetWorkerVersion, MethodGetConnectionStatus, MethodGetHardwareSnapshot} {
		var r map[string]string
		if err := c.Call(ctx, m, nil, &r); err != nil || r["method"] != m {
			t.Fatalf("%s: %v %v", m, r, err)
		}
	}
	if h.calls.Load() != 5 {
		t.Fatal("wrong handler call count")
	}
	for _, p := range []any{map[string]int{"x": 1}, []int{}, json.RawMessage("null")} {
		if err := c.Call(ctx, MethodGetWorkerVersion, p, nil); err == nil {
			t.Fatal("accepted invalid parameters")
		}
	}
	if err := c.Call(ctx, "ipc.unknown", nil, nil); err == nil {
		t.Fatal("accepted unknown method")
	}
	if h.calls.Load() != 5 {
		t.Fatal("invalid request reached handler")
	}
	var r map[string]string
	if err := c.Call(ctx, MethodGetWorkerVersion, map[string]any{}, &r); err != nil {
		t.Fatal(err)
	}
}
func TestSessionWrongKey(t *testing.T) {
	_, h, _, dial := testSession(t)
	c := dial(bytes.Repeat([]byte{0x43}, 32))
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := c.Call(ctx, MethodGetWorkerVersion, nil, nil); !errors.Is(err, ErrAuthentication) {
		t.Fatalf("expected authentication failure: %v", err)
	}
	if h.calls.Load() != 0 {
		t.Fatal("unauthenticated request reached handler")
	}
}
func TestSessionConcurrentCalls(t *testing.T) {
	_, h, key, dial := testSession(t)
	c := dial(key)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var r map[string]string
			if err := c.Call(ctx, MethodGetWorkerStatus, nil, &r); err != nil || r["method"] != MethodGetWorkerStatus {
				t.Errorf("call: %v %v", r, err)
			}
		}()
	}
	wg.Wait()
	if h.calls.Load() != 12 {
		t.Fatal("wrong call count")
	}
}
func TestSessionReplayAndRoleSeparation(t *testing.T) {
	key := bytes.Repeat([]byte{42}, 32)
	a, _ := nonce()
	b, _ := nonce()
	c, _ := nonce()
	p := proof(key, "client", a, b)
	if verifyProof(p, proof(key, "client", a, c)) || verifyProof(p, proof(key, "server", a, b)) {
		t.Fatal("reused proof accepted")
	}
}
func TestSessionBusyAndReconnect(t *testing.T) {
	s, _, key, dial := testSession(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	c := dial(key)
	if err := c.Call(ctx, MethodGetWorkerVersion, nil, nil); err != nil {
		t.Fatal(err)
	}
	other := dial(key)
	if err := other.Call(ctx, MethodGetWorkerVersion, nil, nil); err == nil {
		t.Fatal("second client accepted")
	}
	_ = c.Close()
	for {
		s.mu.Lock()
		active := s.active != nil
		s.mu.Unlock()
		if !active {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("session not released")
		case <-time.After(time.Millisecond):
		}
	}
	c = dial(key)
	if err := c.Call(ctx, MethodGetWorkerVersion, nil, nil); err != nil {
		t.Fatal(err)
	}
}
func TestSessionCancelledHandshake(t *testing.T) {
	a, b := net.Pipe()
	defer b.Close()
	c, err := NewClient(wrapStreamConn(a), bytes.Repeat([]byte{42}, 32))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if err = c.Call(ctx, MethodGetWorkerVersion, nil, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected cancellation: %v", err)
	}
}

func TestSessionRejectsUnauthenticatedRequest(t *testing.T) {
	s, h, _, _ := testSession(t)
	raw, err := net.DialTimeout("tcp", s.transport.Addr(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	conn := wrapStreamConn(raw)
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(time.Second))
	req, err := NewRequest(MethodGetHardwareSnapshot, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = sendMessage(conn, req); err != nil {
		t.Fatal(err)
	}
	if _, err = receiveMessage(conn); err == nil {
		t.Fatal("unauthenticated response received")
	}
	if h.calls.Load() != 0 {
		t.Fatal("unauthenticated request reached handler")
	}
}

func TestSessionRejectsInvalidClientProof(t *testing.T) {
	s, h, _, _ := testSession(t)
	raw, err := net.DialTimeout("tcp", s.transport.Addr(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	conn := wrapStreamConn(raw)
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(time.Second))
	cn, err := nonce()
	if err != nil {
		t.Fatal(err)
	}
	hello, err := NewRequest("ipc.handshake", map[string]string{"nonce": cn})
	if err != nil {
		t.Fatal(err)
	}
	if err = sendMessage(conn, hello); err != nil {
		t.Fatal(err)
	}
	if _, err = receiveMessage(conn); err != nil {
		t.Fatal(err)
	}
	auth, err := NewRequest("ipc.authenticate", map[string]string{"proof": "invalid"})
	if err != nil {
		t.Fatal(err)
	}
	if err = sendMessage(conn, auth); err != nil {
		t.Fatal(err)
	}
	if _, err = receiveMessage(conn); err == nil {
		t.Fatal("invalid proof accepted")
	}
	if h.calls.Load() != 0 {
		t.Fatal("unauthenticated request reached handler")
	}
}
