package ipc

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"
)

type Handler interface {
	Handle(context.Context, string, json.RawMessage) (any, *Error)
}
type Server struct {
	transport Transport
	handler   Handler
	key       [SessionKeySize]byte
	mu        sync.Mutex
	active    Conn
	closed    bool
	started   bool
	closeOnce sync.Once
	closeErr  error
	sessions  sync.WaitGroup
}

func NewServer(transport Transport, handler Handler, key []byte) (*Server, error) {
	if transport == nil || handler == nil || len(key) != SessionKeySize {
		return nil, fmt.Errorf("invalid IPC server configuration")
	}
	s := &Server{transport: transport, handler: handler}
	copy(s.key[:], key)
	return s, nil
}
func (s *Server) Start(parent context.Context) error {
	s.mu.Lock()
	if s.started || s.closed {
		s.mu.Unlock()
		return fmt.Errorf("IPC server already started or closed")
	}
	s.started = true
	s.mu.Unlock()
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { _ = s.Close() })
	defer stop()
	defer func() { cancel(); _ = s.Close(); s.sessions.Wait() }()
	for {
		conn, err := s.transport.Accept()
		if err != nil {
			s.mu.Lock()
			closed := s.closed
			s.mu.Unlock()
			if closed || ctx.Err() != nil {
				return nil
			}
			return err
		}
		s.mu.Lock()
		if s.closed || s.active != nil {
			s.mu.Unlock()
			_ = conn.Close()
			continue
		}
		s.active = conn
		s.sessions.Add(1)
		s.mu.Unlock()
		go func() { defer s.sessions.Done(); s.handleSession(ctx, conn) }()
	}
}
func (s *Server) Close() error {
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.closed = true
		conn := s.active
		s.mu.Unlock()
		if conn != nil {
			_ = conn.Close()
		}
		s.closeErr = s.transport.Close()
	})
	return s.closeErr
}
func (s *Server) handleSession(ctx context.Context, conn Conn) {
	defer func() {
		_ = conn.Close()
		s.mu.Lock()
		if s.active == conn {
			s.active = nil
		}
		s.mu.Unlock()
	}()
	if err := serverHandshake(conn, s.key[:]); err != nil {
		return
	}
	for ctx.Err() == nil {
		if err := conn.SetDeadline(time.Now().Add(callTimeout)); err != nil {
			return
		}
		msg, err := receiveMessage(conn)
		if err != nil {
			return
		}
		var resp *Message
		switch {
		case !requestShape(msg):
			return
		case !ValidateMethod(msg.Method):
			resp = NewErrorResponse(msg.ID, ErrCodeMethodNotFound, "unknown method")
		default:
			var p map[string]json.RawMessage
			if !IsManagementMethod(msg.Method) &&
				len(msg.Params) > 0 &&
				(decodeStrict(msg.Params, &p) != nil || len(p) != 0) {
				resp = NewErrorResponse(msg.ID, ErrCodeInvalidParams, "expected empty parameters")
				break
			}
			result, ipcErr := s.handler.Handle(ctx, msg.Method, msg.Params)
			if ipcErr != nil {
				resp = NewErrorResponse(msg.ID, ipcErr.Code, ipcErr.Message)
			} else if result == nil {
				resp = NewErrorResponse(msg.ID, ErrCodeInternal, "missing result")
			} else {
				resp, err = NewResponse(msg.ID, result)
				if err != nil {
					resp = NewErrorResponse(msg.ID, ErrCodeInternal, "invalid result")
				}
			}
		}
		if err = conn.SetDeadline(
			time.Now().Add(10 * time.Second),
		); err != nil {
			notifyResponseFailed(
				ctx, s.handler, msg.Method, resp,
			)
			return
		}
		if err = sendMessage(conn, resp); err != nil {
			notifyResponseFailed(
				ctx, s.handler, msg.Method, resp,
			)
			return
		}

		notifyResponseWritten(
			ctx,
			s.handler,
			msg.Method,
			resp,
		)
	}
}
