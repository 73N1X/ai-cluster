//go:build windows || linux

package main

import "testing"

func TestDiskSpace(t *testing.T) {
	free, total, err := diskSpace(t.TempDir())

	if err != nil {
		t.Fatal(err)
	}

	if total == 0 || free > total {
		t.Fatalf(
			"Invalid disk capacity: free=%d total=%d",
			free, total,
		)
	}
}
