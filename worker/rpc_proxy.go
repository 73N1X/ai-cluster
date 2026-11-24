package main

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"sync"
)

const rpcPrivatePort = 50052

type rpcProxy struct {
	listener net.Listener
	cancel   context.CancelFunc
	done     chan struct{}
	once     sync.Once
}

func (p *rpcProxy) Close() {

	p.once.Do(func() {
		p.cancel()
		p.listener.Close()
	})

	<-p.done
}

func (p *rpcProxy) Address() string {
	return p.listener.Addr().String()
}

func newRPCProxy(
	parent context.Context,
	listener net.Listener,
	handler func(context.Context, net.Conn),
) *rpcProxy {

	ctx, cancel := context.WithCancel(parent)

	p := &rpcProxy{
		listener: listener,
		cancel:   cancel,
		done:     make(chan struct{}),
	}

	go func() {

		defer close(p.done)

		stop := context.AfterFunc(ctx, func() {
			listener.Close()
		})

		defer stop()

		var connections sync.WaitGroup

		defer func() {
			cancel()
			listener.Close()
			connections.Wait()
		}()

		// Limit concurrent connections per session.
		slots := make(chan struct{}, 4)

		for {

			conn, err := listener.Accept()

			if err != nil {
				return
			}

			select {

			case slots <- struct{}{}:

			default:
				conn.Close()
				continue
			}

			connections.Add(1)

			go func(conn net.Conn) {

				defer connections.Done()

				defer func() {
					<-slots
				}()

				defer conn.Close()

				stop := context.AfterFunc(ctx, func() {
					conn.Close()
				})

				defer stop()

				handler(ctx, conn)

			}(conn)
		}
	}()

	return p
}

func (n *NetworkManager) startRPCParticipantProxy(
	ctx context.Context,
	coordinatorID string,
	credential string,
	localPort int,
) (*rpcProxy, error) {

	if _, err := decodeRPCSessionToken(
		credential,
	); err != nil {

		return nil, err
	}

	if localPort <= 0 || localPort > 65535 {
		return nil, fmt.Errorf("invalid local RPC port")
	}

	if !workerHostname.MatchString(
		"cluster-" + coordinatorID,
	) {
		return nil, fmt.Errorf("invalid coordinator identity")
	}

	peer, err := n.resolveJobTarget(
		ctx, coordinatorID,
	)

	if err != nil {
		return nil, err
	}

	if !validRPCPrivateAddress(peer) ||
		!validRPCPrivateAddress(n.Address) ||
		peer == n.Address {

		return nil, fmt.Errorf(
			"invalid RPC coordinator address",
		)
	}

	listener, err := n.server.Listen(
		"tcp",
		net.JoinHostPort(
			n.Address,
			strconv.Itoa(rpcPrivatePort),
		),
	)

	if err != nil {
		return nil, err
	}

	localAddress := net.JoinHostPort(
		"127.0.0.1",
		strconv.Itoa(localPort),
	)

	return newRPCProxy(
		ctx,
		listener,
		func(ctx context.Context, conn net.Conn) {

			if !validRPCPeer(
				conn.RemoteAddr(), peer,
			) {
				return
			}

			if err := authenticateRPCServer(
				conn, credential,
			); err != nil {
				return
			}

			local, err := (&net.Dialer{}).DialContext(
				ctx, "tcp", localAddress,
			)

			if err != nil {
				return
			}

			_ = relayRPCConnection(
				ctx, conn, local,
			)
		},
	), nil
}

func (n *NetworkManager) startRPCCoordinatorProxy(
	ctx context.Context,
	participantID string,
	credential string,
) (*rpcProxy, error) {

	if _, err := decodeRPCSessionToken(
		credential,
	); err != nil {

		return nil, err
	}

	if !workerHostname.MatchString(
		"cluster-" + participantID,
	) {
		return nil, fmt.Errorf("invalid participant identity")
	}

	peer, err := n.resolveJobTarget(
		ctx, participantID,
	)

	if err != nil {
		return nil, err
	}

	if !validRPCPrivateAddress(peer) ||
		peer == n.Address {

		return nil, fmt.Errorf(
			"invalid RPC participant address",
		)
	}

	listener, err := net.Listen(
		"tcp4", "127.0.0.1:0",
	)

	if err != nil {
		return nil, err
	}

	endpoint := net.JoinHostPort(
		peer,
		strconv.Itoa(rpcPrivatePort),
	)

	return newRPCProxy(
		ctx,
		listener,
		func(ctx context.Context, conn net.Conn) {

			remote, err := n.server.Dial(
				ctx, "tcp", endpoint,
			)

			if err != nil {
				return
			}

			defer remote.Close()

			stop := context.AfterFunc(ctx, func() {
				remote.Close()
			})

			defer stop()

			if err := authenticateRPCClient(
				remote, credential,
			); err != nil {
				return
			}

			_ = relayRPCConnection(
				ctx, conn, remote,
			)
		},
	), nil
}
