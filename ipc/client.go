package ipc

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

type Client struct {
	conn          Conn
	key           [SessionKeySize]byte
	gate          chan struct{}
	authenticated bool
}

func NewClient(conn Conn, key []byte) (*Client, error) {
	if conn == nil || len(key) != SessionKeySize {
		return nil, fmt.Errorf("invalid IPC client configuration")
	}
	c := &Client{conn: conn, gate: make(chan struct{}, 1)}
	copy(c.key[:], key)
	return c, nil
}
func (c *Client) Call(ctx context.Context, method string, params, result any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case c.gate <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-c.gate }()
	if err := ctx.Err(); err != nil {
		return err
	}
	// A cancellation makes the stream unusable, so close it rather than risk consuming a stale response.
	stop := context.AfterFunc(ctx, func() { _ = c.conn.Close() })
	defer stop()
	fail := func(err error) error {
		_ = c.conn.Close()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if d, ok := ctx.Deadline(); ok && !time.Now().Before(d) {
			return context.DeadlineExceeded
		}
		return err
	}
	if !c.authenticated {
		if err := clientHandshake(ctx, c.conn, c.key[:]); err != nil {
			return fail(err)
		}
		c.authenticated = true
	}
	req, err := NewRequest(method, params)
	if err != nil {
		return err
	}
	if err = c.conn.SetDeadline(deadline(ctx, callTimeout)); err != nil {
		return fail(err)
	}
	if err = sendMessage(c.conn, req); err != nil {
		return fail(err)
	}
	resp, err := receiveMessage(c.conn)
	if err != nil {
		return fail(err)
	}
	if !responseShape(resp, req.ID) {
		return fail(fmt.Errorf("invalid IPC response"))
	}
	if err = ctx.Err(); err != nil {
		return fail(err)
	}
	if resp.Error != nil {
		return fmt.Errorf("ipc error %d: %s", resp.Error.Code, resp.Error.Message)
	}
	if result != nil {
		if err = json.Unmarshal(resp.Result, result); err != nil {
			return fail(err)
		}
	}
	return nil
}
func (c *Client) Close() error { return c.conn.Close() }
