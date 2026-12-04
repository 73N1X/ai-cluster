//go:build !windows && !linux

package main

import (
	"fmt"
	"os"
)

func tryArtifactFileLock(
	file *os.File,
) (bool, error) {
	return false, fmt.Errorf(
		"shared artifact locking unsupported",
	)
}

func unlockArtifactFile(file *os.File) {}
