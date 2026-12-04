package main

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func elasticRPCTestScope() elasticRPCScope {
	return elasticRPCScope{JobID: fmt.Sprintf("%064x", 1), PlanSHA256: fmt.Sprintf("%064x", 2)}
}
func elasticRPCTestToken(i int) string { return fmt.Sprintf("%064x", 100+i) }
func elasticRPCTestListener(t *testing.T) net.Listener {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l
}

// Fake GPU: every byte is echoed with a GPU-specific marker. No CUDA required.
func elasticRPCTestTarget(t *testing.T, marker byte) (string, *atomic.Int32) {
	t.Helper()
	l := elasticRPCTestListener(t)
	count := new(atomic.Int32)
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer wg.Wait()
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			count.Add(1)
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer c.Close()
				stop := context.AfterFunc(ctx, func() { c.Close() })
				defer stop()
				var b [1]byte
				for {
					if _, err := io.ReadFull(c, b[:]); err != nil {
						return
					}
					if err := elasticRPCWrite(c, []byte{marker, b[0]}); err != nil {
						return
					}
				}
			}()
		}
	}()
	t.Cleanup(func() { cancel(); l.Close(); <-done })
	return l.Addr().String(), count
}
func elasticRPCTestDial(t *testing.T, address string) net.Conn {
	t.Helper()
	c, err := net.DialTimeout("tcp4", address, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
		c.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}
func elasticRPCTestEcho(t *testing.T, c net.Conn, marker byte) {
	t.Helper()
	if err := elasticRPCWrite(c, []byte{42}); err != nil {
		t.Fatal(err)
	}
	var got [2]byte
	if _, err := io.ReadFull(c, got[:]); err != nil {
		t.Fatal(err)
	}
	if got != [2]byte{marker, 42} {
		t.Fatalf("wrong GPU: got %v", got)
	}
}
func TestElasticRPCTransportMultiplex(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	l := elasticRPCTestListener(t)
	scope := elasticRPCTestScope()
	routes := make(map[int]elasticRPCRoute)
	for i := 0; i < 6; i++ {
		a, _ := elasticRPCTestTarget(t, byte(i))
		routes[i+10] = elasticRPCRoute{elasticRPCTestToken(i), a}
	}
	mux, err := newElasticRPCMux(ctx, l, scope, routes, func(net.Addr) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	defer mux.Close()
	var clients []net.Conn
	for i := 0; i < 6; i++ {
		p, err := newElasticRPCClientProxy(ctx, scope, i+10, elasticRPCTestToken(i), func(ctx context.Context) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp4", mux.Address())
		})
		if err != nil {
			t.Fatal(err)
		}
		defer p.Close()
		c := elasticRPCTestDial(t, p.Address())
		clients = append(clients, c)
		elasticRPCTestEcho(t, c, byte(i))
	}
	// All six channels are still open, exceeding the old global limit of four.
	for i, c := range clients {
		elasticRPCTestEcho(t, c, byte(i))
	}
	// Stop the participant and ensure all active streams terminate.
	mux.Close()
	for _, c := range clients {
		var b [1]byte
		if _, err := c.Read(b[:]); err == nil {
			t.Fatal("active channel survived shutdown")
		} else if e, ok := err.(net.Error); ok && e.Timeout() {
			t.Fatal("channel did not close")
		}
	}
}
func TestElasticRPCTransportRejectAuthentication(t *testing.T) {
	addr, count := elasticRPCTestTarget(t, 7)
	l := elasticRPCTestListener(t)
	scope := elasticRPCTestScope()
	mux, err := newElasticRPCMux(context.Background(), l, scope, map[int]elasticRPCRoute{5: {elasticRPCTestToken(5), addr}}, func(net.Addr) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	defer mux.Close()
	cases := []struct {
		index int
		token string
		scope elasticRPCScope
	}{
		{5, elasticRPCTestToken(6), scope}, {6, elasticRPCTestToken(5), scope},
		{5, elasticRPCTestToken(5), elasticRPCScope{fmt.Sprintf("%064x", 3), scope.PlanSHA256}},
		{5, elasticRPCTestToken(5), elasticRPCScope{scope.JobID, fmt.Sprintf("%064x", 4)}},
	}
	for _, tc := range cases {
		c := elasticRPCTestDial(t, mux.Address())
		key, err := elasticRPCKey(tc.token)
		if err != nil {
			t.Fatal(err)
		}
		if err := elasticRPCClientHandshake(c, tc.scope, tc.index, key); err == nil {
			t.Fatal("unauthorized channel authenticated")
		}
		c.Close()
	}
	if count.Load() != 0 {
		t.Fatal("unauthorized connection reached local GPU")
	}
	c := elasticRPCTestDial(t, mux.Address())
	key, _ := elasticRPCKey(elasticRPCTestToken(5))
	if err := elasticRPCClientHandshake(c, scope, 5, key); err != nil {
		t.Fatal(err)
	}
	elasticRPCTestEcho(t, c, 7)
}
func TestElasticRPCTransportReplay(t *testing.T) {
	addr, count := elasticRPCTestTarget(t, 7)
	l := elasticRPCTestListener(t)
	scope := elasticRPCTestScope()
	token := elasticRPCTestToken(5)
	key, _ := elasticRPCKey(token)
	mux, err := newElasticRPCMux(context.Background(), l, scope, map[int]elasticRPCRoute{5: {token, addr}}, func(net.Addr) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	defer mux.Close()
	var hello [48]byte
	copy(hello[:8], elasticRPCMagic)
	binary.BigEndian.PutUint64(hello[8:16], 5)
	hello[16] = 77
	c := elasticRPCTestDial(t, mux.Address())
	if err := elasticRPCWrite(c, hello[:]); err != nil {
		t.Fatal(err)
	}
	var challenge [64]byte
	if _, err := io.ReadFull(c, challenge[:]); err != nil {
		t.Fatal(err)
	}
	proof := elasticRPCProof(key, scope, 'C', hello[:], challenge[:32])
	if err := elasticRPCWrite(c, proof); err != nil {
		t.Fatal(err)
	}
	var ack [1]byte
	if _, err := io.ReadFull(c, ack[:]); err != nil || ack[0] != 1 {
		t.Fatalf("valid handshake failed: %v", err)
	}
	elasticRPCTestEcho(t, c, 7)
	c.Close()
	replay := elasticRPCTestDial(t, mux.Address())
	if err := elasticRPCWrite(replay, hello[:]); err != nil {
		t.Fatal(err)
	}
	var fresh [64]byte
	if _, err := io.ReadFull(replay, fresh[:]); err != nil {
		t.Fatal(err)
	}
	if fresh == challenge {
		t.Fatal("server challenge reused")
	}
	if err := elasticRPCWrite(replay, proof); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(replay, ack[:]); err == nil {
		t.Fatal("replay accepted")
	}
	if count.Load() != 1 {
		t.Fatal("replay reached local GPU")
	}
}
func TestElasticRPCTransportPeerAndRoutes(t *testing.T) {
	addr, count := elasticRPCTestTarget(t, 7)
	scope := elasticRPCTestScope()
	token := elasticRPCTestToken(1)
	for _, routes := range []map[int]elasticRPCRoute{
		nil, {-1: {token, addr}}, {1: {"bad", addr}}, {1: {token, "100.64.0.2:50052"}}, {1: {token, addr}, 2: {token, "127.0.0.1:40000"}}, {1: {token, addr}, 2: {elasticRPCTestToken(2), addr}},
	} {
		if _, err := prepareElasticRPCRoutes(routes); err == nil {
			t.Fatal("invalid routes accepted")
		}
	}
	l := elasticRPCTestListener(t)
	mux, err := newElasticRPCMux(context.Background(), l, scope, map[int]elasticRPCRoute{1: {token, addr}}, func(net.Addr) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	defer mux.Close()
	c := elasticRPCTestDial(t, mux.Address())
	key, _ := elasticRPCKey(token)
	if err := elasticRPCClientHandshake(c, scope, 1, key); err == nil {
		t.Fatal("foreign peer authenticated")
	}
	if count.Load() != 0 {
		t.Fatal("foreign peer reached local GPU")
	}
}
func TestElasticRPCTransportConnectionBudget(t *testing.T) {
	addr, _ := elasticRPCTestTarget(t, 7)
	addr2, _ := elasticRPCTestTarget(t, 8)
	scope := elasticRPCTestScope()
	l := elasticRPCTestListener(t)
	mux, err := newElasticRPCMux(context.Background(), l, scope, map[int]elasticRPCRoute{1: {elasticRPCTestToken(1), addr}, 2: {elasticRPCTestToken(2), addr2}}, func(net.Addr) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	defer mux.Close()
	for i := 0; i < elasticRPCConnectionsPerGPU; i++ {
		c := elasticRPCTestDial(t, mux.Address())
		key, _ := elasticRPCKey(elasticRPCTestToken(1))
		if err := elasticRPCClientHandshake(c, scope, 1, key); err != nil {
			t.Fatal(err)
		}
		elasticRPCTestEcho(t, c, 7)
	}
	c := elasticRPCTestDial(t, mux.Address())
	key, _ := elasticRPCKey(elasticRPCTestToken(1))
	if err := elasticRPCClientHandshake(c, scope, 1, key); err == nil {
		t.Fatal("GPU channel exceeded connection budget")
	}
	c.Close()
	c = elasticRPCTestDial(t, mux.Address())
	key, _ = elasticRPCKey(elasticRPCTestToken(2))
	if err := elasticRPCClientHandshake(c, scope, 2, key); err != nil {
		t.Fatal(err)
	}
	elasticRPCTestEcho(t, c, 8)
}
func TestElasticRPCTransportCancelHandshake(t *testing.T) {
	addr, _ := elasticRPCTestTarget(t, 7)
	l := elasticRPCTestListener(t)
	mux, err := newElasticRPCMux(context.Background(), l, elasticRPCTestScope(), map[int]elasticRPCRoute{1: {elasticRPCTestToken(1), addr}}, func(net.Addr) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	defer mux.Close()
	c := elasticRPCTestDial(t, mux.Address())
	if err := elasticRPCWrite(c, []byte("I")); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { mux.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("shutdown blocked on handshake")
	}
}
