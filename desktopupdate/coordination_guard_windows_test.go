//go:build windows

package desktopupdate

import "testing"

func TestWindowsDownloadGuardExclusive(t *testing.T) {

	root := t.TempDir()

	release, busy, err := acquireDownloadGuard(root)

	if err != nil || busy || release == nil {
		t.Fatalf(
			"first guard acquisition failed: %v", err,
		)
	}

	defer release()

	second, busy, err := acquireDownloadGuard(root)

	if second != nil {
		defer second()
	}

	if err != nil || !busy {
		t.Fatalf(
			"second guard was not excluded: %v", err,
		)
	}

	release()

	third, busy, err := acquireDownloadGuard(root)

	if err != nil || busy || third == nil {
		t.Fatalf(
			"guard was not released: %v", err,
		)
	}

	third()
}
