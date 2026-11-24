package main

import (
	"ai-cluster/protocol"
	"context"
	"sync"

	"github.com/coder/websocket"
)

var masterControlTransport = struct {
	sync.RWMutex
	connections map[string]*websocket.Conn
}{
	connections: make(map[string]*websocket.Conn),
}

func registerMasterControl(
	workerID string,
	conn *websocket.Conn,
) {
	masterControlTransport.Lock()
	defer masterControlTransport.Unlock()

	masterControlTransport.connections[workerID] = conn
}

func unregisterMasterControl(
	workerID string,
	conn *websocket.Conn,
) {
	masterControlTransport.Lock()
	defer masterControlTransport.Unlock()

	if masterControlTransport.connections[workerID] == conn {
		delete(masterControlTransport.connections, workerID)
	}
}

func masterControlConnected(workerID string) bool {
	masterControlTransport.RLock()
	defer masterControlTransport.RUnlock()

	return masterControlTransport.connections[workerID] != nil
}

func cancelWorkerInference(
	ctx context.Context,
	workerID, jobID string,
) error {

	masterControlTransport.RLock()
	conn := masterControlTransport.connections[workerID]
	masterControlTransport.RUnlock()

	if conn == nil {
		return nil
	}

	return sendInferenceStreamControl(
		ctx,
		conn,
		protocol.ControlInferenceCancel,
		jobID,
		0,
	)
}
