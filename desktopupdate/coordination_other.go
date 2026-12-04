//go:build !windows

package desktopupdate

func acquireDownloadGuard(
	root string,
) (func(), bool, error) {

	return func() {}, false, nil
}
