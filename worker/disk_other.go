//go:build !windows && !linux

package main

import "errors"

func diskSpace(path string) (uint64, uint64, error) {
	return 0, 0, errors.New(
		"Disk telemetry unsupported on this platform",
	)
}
