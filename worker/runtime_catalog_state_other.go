//go:build !windows

package main

import "os"

func replaceRuntimeCatalogState(
	source, destination string,
) error {
	return os.Rename(source, destination)
}
