package main

import (
	"ai-cluster/protocol"
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

var workerControlTransport struct {
	sync.RWMutex
	conn *websocket.Conn
}

func registerWorkerControl(conn *websocket.Conn) {
	workerControlTransport.Lock()
	defer workerControlTransport.Unlock()

	workerControlTransport.conn = conn
}

func unregisterWorkerControl(conn *websocket.Conn) {
	workerControlTransport.Lock()
	defer workerControlTransport.Unlock()

	if workerControlTransport.conn == conn {
		workerControlTransport.conn = nil
	}
}

func workerControlConnected() bool {
	workerControlTransport.RLock()
	defer workerControlTransport.RUnlock()

	return workerControlTransport.conn != nil
}

func sendWorkerControlEvent(
	ctx context.Context,
	event protocol.ControlEvent,
) error {

	workerControlTransport.RLock()
	conn := workerControlTransport.conn
	workerControlTransport.RUnlock()

	if conn == nil {
		return fmt.Errorf("worker control channel unavailable")
	}

	writeCtx, cancel := context.WithTimeout(
		ctx, 5*time.Second,
	)

	defer cancel()

	return wsjson.Write(writeCtx, conn, event)
}
