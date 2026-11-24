//go:build windows

package main

import "golang.org/x/sys/windows"

func diskSpace(path string) (uint64, uint64, error) {
	directory, err := windows.UTF16PtrFromString(path)

	if err != nil {
		return 0, 0, err
	}

	var available uint64
	var total uint64
	var free uint64

	err = windows.GetDiskFreeSpaceEx(
		directory,
		&available,
		&total,
		&free,
	)

	if err != nil {
		return 0, 0, err
	}

	return available, total, nil
}
