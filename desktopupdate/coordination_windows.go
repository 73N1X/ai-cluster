//go:build windows

package desktopupdate

import (
	"ai-cluster/lifecycle"
	"errors"
	"path/filepath"
	"strings"
)

func acquireDownloadGuard(
	root string,
) (func(), bool, error) {

	absolute, err := filepath.Abs(root)
	if err != nil {
		return nil, false, err
	}

	canonical, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return nil, false, err
	}

	identity := "inferion-desktop-download:" +
		strings.ToLower(filepath.Clean(canonical))

	release, err :=
		lifecycle.AcquireInstallationGuard(identity)

	if errors.Is(err, lifecycle.ErrInstallationBusy) {
		return nil, true, nil
	}

	return release, false, err
}
