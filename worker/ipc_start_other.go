//go:build !windows

package main

import "context"

func startDesktopIPC(_ context.Context, _ *ipcWorkerHandler) func() { return func() {} }
