//go:build windows

package ipc

import (
	"context"
	"crypto/rand"
	"testing"
	"time"
)

func TestSessionWindowsNamedPipe(t *testing.T) {
	id, err := nonce()
	if err != nil {
		t.Fatal(err)
	}
	transport, err := NewPipeTransport("https://ipc-test.invalid/"+id, "dev")
	if err != nil {
		t.Fatal(err)
	}
	key := make([]byte, SessionKeySize)
	if _, err = rand.Read(key); err != nil {
		_ = transport.Close()
		t.Fatal(err)
	}
	h := &testHandler{}
	s, err := NewServer(transport, h, key)
	if err != nil {
		_ = transport.Close()
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- s.Start(ctx) }()
	defer func() {
		cancel()
		_ = s.Close()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(2 * time.Second):
			t.Error("named pipe shutdown blocked")
		}
	}()
	for i := 0; i < 3; i++ {
		conn, err := DialPipeContext(ctx, transport.Addr())
		if err != nil {
			t.Fatal(err)
		}
		c, err := NewClient(conn, key)
		if err != nil {
			_ = conn.Close()
			t.Fatal(err)
		}
		var result map[string]string
		err = c.Call(ctx, MethodGetWorkerVersion, nil, &result)
		_ = c.Close()
		if err != nil || result["method"] != MethodGetWorkerVersion {
			t.Fatalf("round trip failed: %v %v", result, err)
		}
		for {
			s.mu.Lock()
			active := s.active != nil
			s.mu.Unlock()
			if !active {
				break
			}
			select {
			case <-ctx.Done():
				t.Fatal("named pipe session not released")
			case <-time.After(5 * time.Millisecond):
			}
		}
	}
	if h.calls.Load() != 3 {
		t.Fatal("incorrect call count")
	}
}
