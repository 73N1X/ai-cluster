//go:build windows

package main

import (
	"ai-cluster/ipc"
	"context"
	"log"
	"time"
)

// Noncritical local UI: failure does not stop inference or remote connectivity.
func startDesktopIPC(ctx context.Context, h *ipcWorkerHandler) func() {
	noop := func() {}
	transport, err := ipc.NewPipeTransport(h.master, h.channel)
	if err != nil {
		log.Printf("Desktop IPC unavailable: %v", err)
		return noop
	}
	key, err := ipc.LoadOrCreateSessionKey(h.master, h.channel)
	if err != nil {
		_ = transport.Close()
		log.Printf("Desktop IPC key unavailable: %v", err)
		return noop
	}
	defer clear(key)
	server, err := ipc.NewServer(transport, h, key)
	if err != nil {
		_ = transport.Close()
		log.Printf("Desktop IPC unavailable: %v", err)
		return noop
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := server.Start(ctx); err != nil && ctx.Err() == nil {
			log.Printf("Desktop IPC stopped: %v", err)
		}
	}()
	log.Printf("Desktop IPC listening: %s", transport.Addr())
	return func() {
		_ = server.Close()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			log.Print("Desktop IPC shutdown timeout")
		}
	}
}
