package ipc

import (
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"sync"
	"time"
)

type Transport interface {
	Accept() (Conn, error)
	Close() error
	Addr() string
}

type Conn interface {
	Read() ([]byte, error)
	Write([]byte) error
	SetDeadline(time.Time) error
	Close() error
	RemoteAddr() string
}

type streamTransport struct {
	listener net.Listener
}

func (t *streamTransport) Accept() (Conn, error) {
	conn, err := t.listener.Accept()

	if err != nil {
		return nil, err
	}

	return wrapStreamConn(conn), nil
}

func (t *streamTransport) Close() error {
	return t.listener.Close()
}

func (t *streamTransport) Addr() string {
	return t.listener.Addr().String()
}

type streamConn struct {
	conn net.Conn

	readMu  sync.Mutex
	writeMu sync.Mutex

	closeOnce sync.Once
	closeErr  error
}

func wrapStreamConn(conn net.Conn) Conn {
	return &streamConn{
		conn: conn,
	}
}

func (c *streamConn) Read() ([]byte, error) {
	c.readMu.Lock()
	defer c.readMu.Unlock()

	var header [FrameHeaderSize]byte

	if _, err := io.ReadFull(
		c.conn,
		header[:],
	); err != nil {
		return nil, err
	}

	size := binary.BigEndian.Uint32(header[:])

	if size == 0 || size > MaxMessageSize {
		return nil, fmt.Errorf(
			"invalid IPC frame size: %d",
			size,
		)
	}

	payload := make([]byte, int(size))

	if _, err := io.ReadFull(
		c.conn,
		payload,
	); err != nil {
		return nil, err
	}

	return payload, nil
}

func (c *streamConn) Write(data []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()

	if len(data) < FrameHeaderSize {
		return fmt.Errorf("invalid IPC frame header")
	}

	size := binary.BigEndian.Uint32(
		data[:FrameHeaderSize],
	)

	if size == 0 ||
		size > MaxMessageSize ||
		int(size) != len(data)-FrameHeaderSize {

		return fmt.Errorf("invalid IPC frame size")
	}

	for len(data) > 0 {

		n, err := c.conn.Write(data)

		if err != nil {
			return err
		}

		if n <= 0 || n > len(data) {
			return io.ErrShortWrite
		}

		data = data[n:]
	}

	return nil
}

func (c *streamConn) SetDeadline(
	deadline time.Time,
) error {
	return c.conn.SetDeadline(deadline)
}

func (c *streamConn) Close() error {
	c.closeOnce.Do(func() {
		c.closeErr = c.conn.Close()
	})

	return c.closeErr
}

func (c *streamConn) RemoteAddr() string {
	return c.conn.RemoteAddr().String()
}
