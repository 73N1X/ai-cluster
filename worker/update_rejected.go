package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
)

func rejectedUpdatePath(dir string, sequence uint64) string {
	return filepath.Join(
		dir,
		"updates",
		updateChannel,
		runtime.GOOS,
		runtime.GOARCH,
		"rejected",
		strconv.FormatUint(sequence, 10),
	)
}

func isUpdateRejected(dir string, sequence uint64) bool {
	if strconv.FormatUint(sequence, 10) ==
		os.Getenv("AI_CLUSTER_SKIP_SEQUENCE") {
		return true
	}

	_, err := os.Stat(rejectedUpdatePath(dir, sequence))

	return err == nil
}

func rejectUpdate(dir string, sequence uint64) error {
	if sequence == 0 {
		return fmt.Errorf("invalid rejected sequence")
	}

	path := rejectedUpdatePath(dir, sequence)

	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}

	return os.WriteFile(path, []byte("rejected\n"), 0600)
}

func persistRejectedUpdate(sequence uint64) error {
	dir, err := os.UserConfigDir()
	if err != nil {
		return err
	}

	return rejectUpdate(
		filepath.Join(dir, "InferionStable"),
		sequence,
	)
}
