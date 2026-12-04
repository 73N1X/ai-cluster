//go:build !windows

package main

import (
	"context"
	"fmt"
)

func handleUpdateMode() bool {
	return false
}

func launchUpdateInstaller(
	ctx context.Context,
	staged string,
	m *UpdateManifest,
) error {
	return fmt.Errorf("automatic installation not supported")
}
