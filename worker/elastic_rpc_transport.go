package main

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"sync"
	"time"
)

const elasticRPCMagic = "IRPCv2\x00\x01"
const elasticRPCMaxHandshakes = 64
const elasticRPCConnectionsPerGPU = 4

type elasticRPCScope struct{ JobID, PlanSHA256 string }
type elasticRPCRoute struct{ Token, LocalAddress string }
type elasticRPCChannel struct {
	key     []byte
	address string
	slots   chan struct{}
}

func elasticRPCKey(value string) ([]byte, error) {
	key, err := hex.DecodeString(value)
	if err != nil || len(key) != 32 || hex.EncodeToString(key) != value {
		return nil, errors.New("invalid elastic RPC identity")
	}
	return key, nil
}
func (s elasticRPCScope) validate() error {
	if _, err := elasticRPCKey(s.JobID); err != nil {
		return err
	}
	if _, err := elasticRPCKey(s.PlanSHA256); err != nil {
		return err
	}
	return nil
}
func elasticRPCProof(key []byte, scope elasticRPCScope, label byte, hello, nonce []byte) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte("inferion-elastic-rpc-v2\x00"))
	m.Write([]byte{label})
	m.Write([]byte(scope.JobID))
	m.Write([]byte(scope.PlanSHA256))
	m.Write(hello)
	m.Write(nonce)
	return m.Sum(nil)
}
func elasticRPCWrite(w io.Writer, data []byte) error {
	n, err := w.Write(data)
	if err == nil && n != len(data) {
		err = io.ErrShortWrite
	}
	return err
}

// Server authentication completes only after verifying the client proof.
// The caller sends the final acknowledgement after opening the local target.
func elasticRPCServerHandshake(c net.Conn, scope elasticRPCScope, routes map[uint64]*elasticRPCChannel) (*elasticRPCChannel, error) {
	if err := c.SetDeadline(time.Now().Add(rpcAuthenticationTimeout)); err != nil {
		return nil, err
	}
	var hello [48]byte // magic + uint64 allocation index + client nonce
	if _, err := io.ReadFull(c, hello[:]); err != nil {
		return nil, err
	}
	if string(hello[:8]) != elasticRPCMagic {
		return nil, errors.New("invalid elastic RPC header")
	}
	route := routes[binary.BigEndian.Uint64(hello[8:16])]
	if route == nil {
		return nil, errors.New("unknown elastic RPC allocation")
	}
	var challenge [64]byte
	if _, err := rand.Read(challenge[:32]); err != nil {
		return nil, err
	}
	copy(challenge[32:], elasticRPCProof(route.key, scope, 'S', hello[:], challenge[:32]))
	if err := elasticRPCWrite(c, challenge[:]); err != nil {
		return nil, err
	}
	var proof [32]byte
	if _, err := io.ReadFull(c, proof[:]); err != nil {
		return nil, err
	}
	if !hmac.Equal(proof[:], elasticRPCProof(route.key, scope, 'C', hello[:], challenge[:32])) {
		return nil, errors.New("elastic RPC client authentication rejected")
	}
	return route, nil
}
func elasticRPCClientHandshake(c net.Conn, scope elasticRPCScope, index int, key []byte) error {
	if index < 0 || len(key) != 32 {
		return errors.New("invalid elastic RPC binding")
	}
	if err := c.SetDeadline(time.Now().Add(rpcAuthenticationTimeout)); err != nil {
		return err
	}
	var hello [48]byte
	copy(hello[:8], elasticRPCMagic)
	binary.BigEndian.PutUint64(hello[8:16], uint64(index))
	if _, err := rand.Read(hello[16:]); err != nil {
		return err
	}
	if err := elasticRPCWrite(c, hello[:]); err != nil {
		return err
	}
	var challenge [64]byte
	if _, err := io.ReadFull(c, challenge[:]); err != nil {
		return err
	}
	if !hmac.Equal(challenge[32:], elasticRPCProof(key, scope, 'S', hello[:], challenge[:32])) {
		return errors.New("elastic RPC server authentication rejected")
	}
	if err := elasticRPCWrite(c, elasticRPCProof(key, scope, 'C', hello[:], challenge[:32])); err != nil {
		return err
	}
	var ack [1]byte
	if _, err := io.ReadFull(c, ack[:]); err != nil {
		return err
	}
	if ack[0] != 1 {
		return errors.New("elastic RPC channel rejected")
	}
	return c.SetDeadline(time.Time{})
}

func prepareElasticRPCRoutes(routes map[int]elasticRPCRoute) (map[uint64]*elasticRPCChannel, error) {
	if len(routes) == 0 {
		return nil, errors.New("missing elastic RPC routes")
	}
	out := make(map[uint64]*elasticRPCChannel, len(routes))
	tokens, addresses := make(map[string]bool), make(map[string]bool)
	for index, route := range routes {
		if index < 0 || tokens[route.Token] || addresses[route.LocalAddress] {
			return nil, errors.New("duplicate or invalid elastic RPC route")
		}
		key, err := elasticRPCKey(route.Token)
		if err != nil {
			return nil, err
		}
		addr, err := netip.ParseAddrPort(route.LocalAddress)
		if err != nil || addr.String() != route.LocalAddress || addr.Addr() != netip.MustParseAddr("127.0.0.1") || addr.Port() < 1024 {
			return nil, errors.New("invalid elastic RPC loopback target")
		}
		tokens[route.Token], addresses[route.LocalAddress] = true, true
		out[uint64(index)] = &elasticRPCChannel{key: key, address: route.LocalAddress, slots: make(chan struct{}, elasticRPCConnectionsPerGPU)}
	}
	return out, nil
}

// One private listener per participant. Global handshake budget, independent
// active connection budget per GPU. No network destination comes from the client.
func newElasticRPCMux(parent context.Context, listener net.Listener, scope elasticRPCScope, routes map[int]elasticRPCRoute, peerOK func(net.Addr) bool) (*rpcProxy, error) {
	if listener == nil {
		return nil, errors.New("missing elastic RPC listener")
	}
	fail := func(err error) (*rpcProxy, error) { listener.Close(); return nil, err }
	if err := parent.Err(); err != nil {
		return fail(err)
	}
	if err := scope.validate(); err != nil {
		return fail(err)
	}
	if peerOK == nil {
		return fail(errors.New("missing elastic RPC peer policy"))
	}
	table, err := prepareElasticRPCRoutes(routes)
	if err != nil {
		return fail(err)
	}
	ctx, cancel := context.WithCancel(parent)
	p := &rpcProxy{listener: listener, cancel: cancel, done: make(chan struct{})}
	go func() {
		defer close(p.done)
		stop := context.AfterFunc(ctx, func() { listener.Close() })
		defer stop()
		var wg sync.WaitGroup
		defer func() { cancel(); listener.Close(); wg.Wait() }()
		handshakes := make(chan struct{}, elasticRPCMaxHandshakes)
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			if !peerOK(conn.RemoteAddr()) {
				conn.Close()
				continue
			}
			select {
			case handshakes <- struct{}{}:
			default:
				conn.Close()
				continue
			}
			wg.Add(1)
			go func(c net.Conn) {
				defer wg.Done()
				defer c.Close()
				stopConn := context.AfterFunc(ctx, func() { c.Close() })
				defer stopConn()
				route, err := elasticRPCServerHandshake(c, scope, table)
				<-handshakes
				if err != nil || ctx.Err() != nil {
					return
				}
				select {
				case route.slots <- struct{}{}:
				default:
					return
				}
				defer func() { <-route.slots }()
				dialCtx, cancelDial := context.WithTimeout(ctx, rpcAuthenticationTimeout)
				local, err := (&net.Dialer{}).DialContext(dialCtx, "tcp4", route.address)
				cancelDial()
				if err != nil {
					return
				}
				defer local.Close()
				if err := elasticRPCWrite(c, []byte{1}); err != nil {
					return
				}
				if err := c.SetDeadline(time.Time{}); err != nil {
					return
				}
				_ = relayRPCConnection(ctx, c, local)
			}(conn)
		}
	}()
	return p, nil
}

// Coordinator-side loopback proxy. The dial function is fixed by the caller
// to an authenticated overlay peer, never by a llama-server connection.
func newElasticRPCClientProxy(parent context.Context, scope elasticRPCScope, index int, token string, dial func(context.Context) (net.Conn, error)) (*rpcProxy, error) {
	if err := parent.Err(); err != nil {
		return nil, err
	}
	if err := scope.validate(); err != nil {
		return nil, err
	}
	key, err := elasticRPCKey(token)
	if err != nil {
		return nil, err
	}
	if index < 0 || dial == nil {
		return nil, fmt.Errorf("invalid elastic RPC client configuration")
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	return newRPCProxy(parent, listener, func(ctx context.Context, local net.Conn) {
		dialCtx, cancel := context.WithTimeout(ctx, 2*rpcAuthenticationTimeout)
		remote, err := dial(dialCtx)
		cancel()
		if err != nil {
			return
		}
		defer remote.Close()
		stop := context.AfterFunc(ctx, func() { remote.Close() })
		defer stop()
		if err := elasticRPCClientHandshake(remote, scope, index, key); err != nil {
			return
		}
		_ = relayRPCConnection(ctx, local, remote)
	}), nil
}
