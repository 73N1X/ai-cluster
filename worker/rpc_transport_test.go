package main

import (
	"context"
	"io"
	"net"
	"testing"
	"time"
)

func TestRPCBidirectionalTransport(t *testing.T) {

	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)

	defer cancel()

	client, left := net.Pipe()
	right, server := net.Pipe()

	defer client.Close()
	defer server.Close()

	deadline := time.Now().Add(5 * time.Second)

	client.SetDeadline(deadline)
	server.SetDeadline(deadline)

	done := make(chan error, 1)

	go func() {
		done <- relayRPCConnection(
			ctx, left, right,
		)
	}()

	request := []byte("RPC request")
	response := []byte("RPC response")

	serverResult := make(chan error, 1)

	go func() {

		received := make([]byte, len(request))

		_, err := io.ReadFull(server, received)

		if err != nil {
			serverResult <- err
			return
		}

		if string(received) != string(request) {
			serverResult <- io.ErrUnexpectedEOF
			return
		}

		_, err = server.Write(response)

		serverResult <- err
	}()

	if _, err := client.Write(request); err != nil {
		t.Fatal(err)
	}

	received := make([]byte, len(response))

	if _, err := io.ReadFull(
		client, received,
	); err != nil {

		t.Fatal(err)
	}

	if string(received) != string(response) {
		t.Fatal("RPC response mismatch")
	}

	if err := <-serverResult; err != nil {
		t.Fatal(err)
	}

	cancel()

	select {

	case <-done:
		t.Log("RPC transport cancelled successfully")

	case <-time.After(time.Second):
		t.Fatal("RPC transport cleanup timed out")
	}
}

func TestRPCProxyShutdown(t *testing.T) {

	listener, err := net.Listen(
		"tcp4", "127.0.0.1:0",
	)

	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(
		context.Background(),
	)

	defer cancel()

	accepted := make(chan struct{})

	proxy := newRPCProxy(
		ctx,
		listener,
		func(ctx context.Context, conn net.Conn) {

			close(accepted)

			_, _ = io.Copy(io.Discard, conn)
		},
	)

	defer proxy.Close()

	client, err := net.DialTimeout(
		"tcp", proxy.Address(), time.Second,
	)

	if err != nil {
		t.Fatal(err)
	}

	defer client.Close()

	select {

	case <-accepted:

	case <-time.After(time.Second):
		t.Fatal("Proxy connection not accepted")
	}

	proxy.Close()

	client.SetReadDeadline(
		time.Now().Add(time.Second),
	)

	var buffer [1]byte

	if _, err := client.Read(buffer[:]); err == nil {
		t.Fatal("Connection survived proxy shutdown")
	}

	t.Log("RPC listener and active connection released")
}
