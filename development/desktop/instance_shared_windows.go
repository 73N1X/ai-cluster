//go:build windows

package main

import (
	"crypto/sha256"
	"errors"
	"fmt"

	"golang.org/x/sys/windows"
)

var errWorkerAlreadyRunning = errors.New("Worker already running")

func acquireWorkerInstance(identity string) (func(), error) {
	sum := sha256.Sum256([]byte(identity))

	name, err := windows.UTF16PtrFromString(
		fmt.Sprintf("Local\\AIClusterWorker-%x", sum),
	)
	if err != nil {
		return nil, err
	}

	handle, err := windows.CreateMutex(nil, false, name)

	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		if handle != 0 {
			windows.CloseHandle(handle)
		}
		return nil, errWorkerAlreadyRunning
	}

	if err != nil {
		return nil, err
	}

	return func() {
		windows.CloseHandle(handle)
	}, nil
}
