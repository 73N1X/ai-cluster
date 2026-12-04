package ipc

import (
	"context"
	"encoding/json"
	"net"
	"sync"
	"testing"
	"time"
)

type managementTransportHandler struct {
	mu sync.Mutex

	calls         []string
	notifications []string

	notified chan string
	failed   chan string
}

func (h *managementTransportHandler) Handle(
	ctx context.Context,
	method string,
	params json.RawMessage,
) (any, *Error) {

	h.mu.Lock()
	h.calls = append(h.calls, method)
	h.mu.Unlock()

	switch method {

	case MethodSetGamingMode:

		var request GamingModeRequest

		if err := decodeStrict(
			params, &request,
		); err != nil {

			return nil, &Error{
				Code:    ErrCodeInvalidParams,
				Message: "Invalid gaming parameters",
			}
		}

		return map[string]bool{
			"enabled": request.Enabled,
		}, nil

	case MethodGetAvailability:

		return nil, &Error{
			Code:    ErrCodeInternal,
			Message: "Simulated management failure",
		}

	default:

		return map[string]bool{
			"ok": true,
		}, nil
	}
}

func (h *managementTransportHandler) AfterResponse(
	ctx context.Context,
	method string,
) {

	h.mu.Lock()

	h.notifications = append(
		h.notifications,
		method,
	)

	h.mu.Unlock()

	h.notified <- method
}

func newManagementTransportSession(
	t *testing.T,
) (
	Conn,
	*managementTransportHandler,
) {

	t.Helper()

	a, b := net.Pipe()

	// Use the real Inferion stream implementation.
	serverConn := wrapStreamConn(a)
	clientConn := wrapStreamConn(b)

	ctx, cancel := context.WithCancel(
		context.Background(),
	)

	key := make([]byte, SessionKeySize)

	for i := range key {
		key[i] = byte(i + 1)
	}

	handler := &managementTransportHandler{
		notified: make(chan string, 16),
		failed:   make(chan string, 16),
	}

	server := &Server{
		handler: handler,
		active:  serverConn,
	}

	copy(server.key[:], key)

	done := make(chan struct{})

	go func() {
		defer close(done)

		server.handleSession(
			ctx,
			serverConn,
		)
	}()

	t.Cleanup(func() {
		cancel()

		_ = clientConn.Close()
		_ = serverConn.Close()

		select {
		case <-done:

		case <-time.After(2 * time.Second):
			t.Error("IPC session failed to terminate")
		}
	})

	handshakeCtx, stop := context.WithTimeout(
		ctx,
		2*time.Second,
	)

	defer stop()

	if err := clientHandshake(
		handshakeCtx,
		clientConn,
		key,
	); err != nil {

		t.Fatal(err)
	}

	return clientConn, handler
}

func managementTransportCall(
	t *testing.T,
	conn Conn,
	method string,
	params any,
) *Message {

	t.Helper()

	request, err := NewRequest(
		method,
		params,
	)

	if err != nil {
		t.Fatal(err)
	}

	if err := conn.SetDeadline(
		time.Now().Add(2 * time.Second),
	); err != nil {
		t.Fatal(err)
	}

	if err := sendMessage(
		conn,
		request,
	); err != nil {
		t.Fatal(err)
	}

	response, err := receiveMessage(conn)

	if err != nil {
		t.Fatal(err)
	}

	if !responseShape(response, request.ID) {
		t.Fatal("invalid response shape")
	}

	return response
}

func TestManagementTransportTypedParameters(t *testing.T) {

	conn, handler :=
		newManagementTransportSession(t)

	for _, enabled := range []bool{true, false} {

		response := managementTransportCall(
			t,
			conn,
			MethodSetGamingMode,
			GamingModeRequest{
				Enabled: enabled,
			},
		)

		if response.Error != nil {
			t.Fatalf(
				"typed request rejected: %+v",
				response.Error,
			)
		}

		var result GamingModeRequest

		if err := decodeStrict(
			response.Result,
			&result,
		); err != nil {

			t.Fatal(err)
		}

		if result.Enabled != enabled {
			t.Fatal("gaming parameter was not preserved")
		}

		select {
		case method := <-handler.notified:

			if method != MethodSetGamingMode {
				t.Fatal("incorrect response notification")
			}

		case <-time.After(time.Second):

			t.Fatal("response notification missing")
		}
	}
}

func TestManagementTransportLegacyValidation(t *testing.T) {

	conn, handler :=
		newManagementTransportSession(t)

	response := managementTransportCall(
		t,
		conn,
		MethodGetWorkerStatus,
		map[string]bool{"unexpected": true},
	)

	if response.Error == nil ||
		response.Error.Code != ErrCodeInvalidParams {

		t.Fatal("legacy method accepted unexpected parameters")
	}

	handler.mu.Lock()
	defer handler.mu.Unlock()

	if len(handler.calls) != 0 ||
		len(handler.notifications) != 0 {

		t.Fatal("invalid legacy request reached handler")
	}
}

func TestManagementTransportHandlerError(t *testing.T) {

	conn, handler :=
		newManagementTransportSession(t)

	response := managementTransportCall(
		t,
		conn,
		MethodGetAvailability,
		nil,
	)

	if response.Error == nil ||
		response.Error.Code != ErrCodeInternal {

		t.Fatal("handler error was not preserved")
	}

	response = managementTransportCall(
		t,
		conn,
		MethodGetWorkerStatus,
		nil,
	)

	if response.Error != nil {
		t.Fatal(response.Error.Message)
	}

	select {
	case method := <-handler.notified:

		if method != MethodGetWorkerStatus {
			t.Fatal("failed response triggered lifecycle hook")
		}

	case <-time.After(time.Second):

		t.Fatal("successful response hook missing")
	}

	handler.mu.Lock()
	defer handler.mu.Unlock()

	if len(handler.notifications) != 1 {
		t.Fatal("unexpected response notifications")
	}
}

func TestManagementTransportUnknownMethod(t *testing.T) {

	conn, handler :=
		newManagementTransportSession(t)

	response := managementTransportCall(
		t,
		conn,
		"ipc.executeCommand",
		nil,
	)

	if response.Error == nil ||
		response.Error.Code != ErrCodeMethodNotFound {

		t.Fatal("unsupported IPC method accepted")
	}

	handler.mu.Lock()
	defer handler.mu.Unlock()

	if len(handler.calls) != 0 {
		t.Fatal("unknown method reached handler")
	}
}

func TestManagementTransportInvalidTypedParameters(t *testing.T) {

	conn, handler :=
		newManagementTransportSession(t)

	response := managementTransportCall(
		t,
		conn,
		MethodSetGamingMode,
		map[string]any{
			"enabled": "invalid",
		},
	)

	if response.Error == nil ||
		response.Error.Code != ErrCodeInvalidParams {

		t.Fatal("invalid typed parameters accepted")
	}

	response = managementTransportCall(
		t,
		conn,
		MethodGetWorkerStatus,
		nil,
	)

	if response.Error != nil {
		t.Fatal(response.Error.Message)
	}

	select {
	case method := <-handler.notified:

		if method != MethodGetWorkerStatus {
			t.Fatal("invalid parameters triggered response hook")
		}

	case <-time.After(time.Second):

		t.Fatal("valid response hook missing")
	}
}

func (h *managementTransportHandler) AfterResponseFailure(
	ctx context.Context,
	method string,
) {
	h.failed <- method
}

func TestManagementTransportDisconnectedBeforeResponse(
	t *testing.T,
) {
	conn, handler := newManagementTransportSession(t)

	request, err := NewRequest(
		MethodStopWorker,
		nil,
	)

	if err != nil {
		t.Fatal(err)
	}

	if err := sendMessage(conn, request); err != nil {
		t.Fatal(err)
	}

	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}

	select {
	case method := <-handler.failed:
		if method != MethodStopWorker {
			t.Fatal("incorrect failure notification")
		}

	case <-time.After(2 * time.Second):
		t.Fatal("missing response failure notification")
	}

	select {
	case <-handler.notified:
		t.Fatal("failed write reported as successful")

	default:
	}
}
