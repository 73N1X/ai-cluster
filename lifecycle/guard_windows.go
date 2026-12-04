//go:build windows

package lifecycle

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"sync"

	"golang.org/x/sys/windows"
)

var ErrInstallationBusy = errors.New(
	"Worker installation or launch is already in progress",
)

// The named object's lifetime acts as a process guard.
// No thread-owned mutex acquisition is required.
//
// All participating Desktop and installer processes must
// use the same executable installation identity.
func AcquireInstallationGuard(
	identity string,
) (func(), error) {

	if identity == "" {
		return nil, fmt.Errorf(
			"missing installation identity",
		)
	}

	sum := sha256.Sum256([]byte(identity))

	name, err := windows.UTF16PtrFromString(
		fmt.Sprintf(
			"Local\\InferionInstallation-%x",
			sum,
		),
	)

	if err != nil {
		return nil, err
	}

	handle, err := windows.CreateMutex(
		nil,
		false,
		name,
	)

	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {

		if handle != 0 {
			_ = windows.CloseHandle(handle)
		}

		return nil, ErrInstallationBusy
	}

	if err != nil {
		return nil, err
	}

	var once sync.Once

	return func() {
		once.Do(func() {
			_ = windows.CloseHandle(handle)
		})
	}, nil
}
