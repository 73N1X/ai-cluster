package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/netip"
	"sync"
)

var rpcPrivatePrefix = netip.MustParsePrefix(
	"100.64.0.0/10",
)

func validRPCPrivateAddress(address string) bool {

	ip, err := netip.ParseAddr(address)

	return err == nil &&
		ip.Is4() &&
		rpcPrivatePrefix.Contains(ip)
}

func validRPCPeer(
	address net.Addr,
	expected string,
) bool {

	if address == nil ||
		!validRPCPrivateAddress(expected) {

		return false
	}

	host, _, err := net.SplitHostPort(
		address.String(),
	)

	if err != nil {
		return false
	}

	return host == expected
}

func relayRPCConnection(
	ctx context.Context,
	left net.Conn,
	right net.Conn,
) error {

	if left == nil || right == nil {
		return fmt.Errorf("invalid RPC connections")
	}

	defer left.Close()
	defer right.Close()

	stop := context.AfterFunc(ctx, func() {
		left.Close()
		right.Close()
	})

	defer stop()

	var copies sync.WaitGroup

	transfer := func(dst, src net.Conn) {

		defer copies.Done()

		_, _ = io.Copy(dst, src)

		// Terminate the complete session if either
		// transport direction stops.
		left.Close()
		right.Close()
	}

	copies.Add(2)

	go transfer(right, left)
	go transfer(left, right)

	copies.Wait()

	return ctx.Err()
}
