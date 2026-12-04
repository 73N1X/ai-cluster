//go:build windows

package main

import (
	"fmt"
	"time"

	"golang.org/x/sys/windows"
)

func waitForWorkerExit(handle windows.Handle) error {
	result, err := windows.WaitForSingleObject(
		handle, 90000,
	)

	if err != nil {
		return err
	}

	if result != windows.WAIT_OBJECT_0 {
		return fmt.Errorf(
			"worker exit wait failed: %d", result,
		)
	}

	return nil
}

func replaceUpdateFile(source, target string) error {
	from, err := windows.UTF16PtrFromString(source)
	if err != nil {
		return err
	}

	to, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}

	var lastErr error

	for attempt := 0; attempt < 20; attempt++ {
		lastErr = windows.MoveFileEx(
			from,
			to,
			windows.MOVEFILE_REPLACE_EXISTING|
				windows.MOVEFILE_WRITE_THROUGH,
		)

		if lastErr == nil {
			return nil
		}

		time.Sleep(500 * time.Millisecond)
	}

	return fmt.Errorf(
		"file replacement failed: %w", lastErr,
	)
}
