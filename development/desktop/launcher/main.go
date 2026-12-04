//go:build windows

package main

import (
	"ai-cluster/desktopupdate"
	"ai-cluster/lifecycle"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unsafe"
)

const launcherVersion = "0.1.0"

var launcherMessageBox = splashUser.NewProc("MessageBoxW")

func showLauncherError(message string) {

	title := splashUTF("Inferion Launcher")
	text := splashUTF(message)

	launcherMessageBox.Call(
		0,
		uintptr(unsafe.Pointer(text)),
		uintptr(unsafe.Pointer(title)),
		0x10,
	)
}

func managedInstallation() (string, error) {

	local := os.Getenv("LOCALAPPDATA")

	if local == "" || !filepath.IsAbs(local) {
		return "", fmt.Errorf("Windows profile unavailable")
	}

	directory := filepath.Join(
		local, "Inferion", "Stable",
	)

	current, err := os.Executable()

	if err != nil {
		return "", err
	}

	expected := filepath.Join(
		directory, "InferionLauncher.exe",
	)

	if !strings.EqualFold(
		filepath.Clean(current),
		filepath.Clean(expected),
	) {
		return "", fmt.Errorf(
			"Inferion Launcher is outside its managed installation",
		)
	}

	return directory, nil
}

func waitForDesktopInstallation(
	directory string,
	identity string,
) error {

	release, err :=
		lifecycle.AcquireInstallationGuard(identity)

	if err == nil {
		release()
		return nil
	}

	if !errors.Is(
		err,
		lifecycle.ErrInstallationBusy,
	) {
		return err
	}

	splash := newNativeUpdateSplash(nil)
	defer splash.close()

	root := filepath.Join(
		directory, ".desktop-updates",
	)

	deadline := time.Now().Add(
		180 * time.Second,
	)

	for {

		if time.Now().After(deadline) {
			return fmt.Errorf(
				"Inferion update is still busy. Please open Inferion again after the installation finishes.",
			)
		}

		progress, progressErr :=
			desktopupdate.ReadSharedProgress(root)

		if progressErr == nil {

			detail := fmt.Sprintf(
				"%.2f / %.2f MiB",
				float64(progress.Downloaded)/1048576,
				float64(progress.Total)/1048576,
			)

			title := "Downloading update..."

			if progress.Downloaded == progress.Total {
				title = "Verifying update..."
			}

			splash.update(
				title,
				detail,
				progress.Downloaded,
				progress.Total,
			)

		} else {

			splash.update(
				"Finishing update...",
				"Waiting for Inferion Desktop installation",
				0, 0,
			)
		}

		release, err :=
			lifecycle.AcquireInstallationGuard(
				identity,
			)

		if err == nil {
			release()
			return nil
		}

		if !errors.Is(
			err,
			lifecycle.ErrInstallationBusy,
		) {
			return err
		}

		time.Sleep(350 * time.Millisecond)
	}
}

func launch() error {

	directory, err := managedInstallation()

	if err != nil {
		return err
	}

	// Keep multiple shortcut clicks from starting
	// competing Launcher processes.
	releaseLauncher, err :=
		lifecycle.AcquireInstallationGuard(
			"inferion-launcher:" +
				strings.ToLower(directory),
		)

	if errors.Is(
		err,
		lifecycle.ErrInstallationBusy,
	) {
		return nil
	}

	if err != nil {
		return err
	}

	defer releaseLauncher()

	desktop := filepath.Join(
		directory, "InferionDesktop.exe",
	)

	identity, err :=
		lifecycle.InstallationIdentity(desktop)

	if err != nil {
		return err
	}

	if err := waitForDesktopInstallation(
		directory, identity,
	); err != nil {
		return err
	}

	info, err := os.Lstat(desktop)

	if err != nil ||
		!info.Mode().IsRegular() {

		return fmt.Errorf(
			"Inferion Desktop executable unavailable",
		)
	}

	// Desktop owns startup download and installation.
	// Launcher never starts a second downloader.
	cmd := exec.Command(desktop)
	cmd.Dir = directory

	if err := cmd.Start(); err != nil {
		return err
	}

	return cmd.Process.Release()
}

func main() {

	if err := launch(); err != nil {
		showLauncherError(err.Error())
		os.Exit(1)
	}
}
