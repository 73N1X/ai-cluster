//go:build !windows

package ipc

import (
	"context"
	"errors"
	"time"
)

var errNotImplemented = errors.New(
	"Inferion IPC transport is not implemented on this platform",
)

func PipeName(
	master string,
	channel string,
) (string, error) {
	return "", errNotImplemented
}

func NewPipeTransport(
	master string,
	channel string,
) (Transport, error) {
	return nil, errNotImplemented
}

func DialPipeContext(
	ctx context.Context,
	name string,
) (Conn, error) {
	return nil, errNotImplemented
}

func DialPipe(
	name string,
	timeout time.Duration,
) (Conn, error) {
	return nil, errNotImplemented
}
