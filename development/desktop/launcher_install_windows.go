//go:build windows

package main

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
)

// The Launcher is embedded in the authenticated Desktop
// release. It inherits the integrity of that signed package.

//go:embed assets/InferionLauncher.exe
var bundledInferionLauncher []byte

func verifyBundledLauncher(path string) error {

	info, err := os.Lstat(path)

	if err != nil {
		return err
	}

	if !info.Mode().IsRegular() ||
		info.Size() != int64(len(bundledInferionLauncher)) {

		return fmt.Errorf(
			"existing Launcher identity differs",
		)
	}

	f, err := os.Open(path)

	if err != nil {
		return err
	}

	defer f.Close()

	hash := sha256.New()

	n, err := io.Copy(
		hash,
		io.LimitReader(
			f,
			int64(len(bundledInferionLauncher))+1,
		),
	)

	if err != nil {
		return err
	}

	expected := sha256.Sum256(
		bundledInferionLauncher,
	)

	if n != info.Size() ||
		fmt.Sprintf("%x", hash.Sum(nil)) !=
			fmt.Sprintf("%x", expected) {

		return fmt.Errorf(
			"existing Launcher checksum differs",
		)
	}

	return nil
}

func installBundledLauncher(
	target string,
) error {

	if len(bundledInferionLauncher) < 1024 {
		return fmt.Errorf("bundled Launcher unavailable")
	}

	if _, err := os.Lstat(target); err == nil {

		// Never overwrite unknown or modified files.
		return verifyBundledLauncher(target)

	} else if !os.IsNotExist(err) {
		return err
	}

	file, err := os.CreateTemp(
		filepath.Dir(target),
		".launcher-",
	)

	if err != nil {
		return err
	}

	name := file.Name()
	defer os.Remove(name)

	if _, err := file.Write(
		bundledInferionLauncher,
	); err != nil {

		file.Close()
		return err
	}

	if err := file.Sync(); err != nil {

		file.Close()
		return err
	}

	if err := file.Close(); err != nil {
		return err
	}

	if err := verifyBundledLauncher(name); err != nil {
		return err
	}

	// Hard-link creation publishes the complete file
	// without overwriting an existing executable.
	if err := os.Link(name, target); err != nil {

		if verifyErr :=
			verifyBundledLauncher(target); verifyErr == nil {

			return nil
		}

		return err
	}

	return verifyBundledLauncher(target)
}

const migrateInferionShortcutsPS = `
$ErrorActionPreference = 'Stop'

$desktop = $env:INFERION_OLD_SHORTCUT_TARGET
$launcher = $env:INFERION_NEW_SHORTCUT_TARGET

if (-not (Test-Path -LiteralPath $launcher -PathType Leaf)) {
    throw 'Managed Launcher unavailable'
}

$wsh = New-Object -ComObject WScript.Shell

$desktopFolder = [string]$wsh.SpecialFolders.Item('Desktop')
$programsFolder = [string]$wsh.SpecialFolders.Item('Programs')

$paths = @()

if ($desktopFolder) {
    $paths += (Join-Path $desktopFolder 'Inferion.lnk')
}

if ($programsFolder) {
    $paths += (Join-Path $programsFolder 'Inferion\Inferion.lnk')
}

foreach ($path in $paths) {

    if (-not (Test-Path -LiteralPath $path -PathType Leaf)) {
        continue
    }

    try {

        $link = $wsh.CreateShortcut($path)

        # Modify only shortcuts created by the original installer.
        # Preserve custom shortcuts and command-line arguments.
        if ($link.TargetPath -ine $desktop) {
            continue
        }

        if (-not [string]::IsNullOrWhiteSpace($link.Arguments)) {
            continue
        }

        $link.TargetPath = $launcher
        $link.WorkingDirectory = Split-Path -Parent $launcher
        $link.Save()

    } catch {
        Write-Error $_ -ErrorAction Continue
    }
}
`

func encodePowerShell(source string) string {

	characters := utf16.Encode([]rune(source))
	raw := make([]byte, len(characters)*2)

	for i, character := range characters {

		binary.LittleEndian.PutUint16(
			raw[i*2:], character,
		)
	}

	return base64.StdEncoding.EncodeToString(raw)
}

func migrateLauncherShortcuts(
	desktop, launcher string,
) error {

	root := os.Getenv("SystemRoot")

	if root == "" || !filepath.IsAbs(root) {
		return fmt.Errorf("Windows system root unavailable")
	}

	powershell := filepath.Join(
		root,
		"System32",
		"WindowsPowerShell",
		"v1.0",
		"powershell.exe",
	)

	ctx, cancel := context.WithTimeout(
		context.Background(),
		15*time.Second,
	)
	defer cancel()

	cmd := exec.CommandContext(
		ctx,
		powershell,
		"-NoProfile",
		"-NonInteractive",
		"-EncodedCommand",
		encodePowerShell(
			migrateInferionShortcutsPS,
		),
	)

	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000,
	}

	cmd.Env = append(
		os.Environ(),
		"INFERION_OLD_SHORTCUT_TARGET="+desktop,
		"INFERION_NEW_SHORTCUT_TARGET="+launcher,
	)

	return cmd.Run()
}

func ensureManagedLauncher() {

	if !isManagedDesktop() {
		return
	}

	desktop, err := managedDesktopTarget()

	if err != nil {
		return
	}

	target := filepath.Join(
		filepath.Dir(desktop),
		"InferionLauncher.exe",
	)

	if strings.EqualFold(desktop, target) {
		return
	}

	if err := installBundledLauncher(target); err != nil {

		log.Printf(
			"Inferion Launcher installation deferred: %v",
			err,
		)

		return
	}

	if err := migrateLauncherShortcuts(
		desktop, target,
	); err != nil {

		log.Printf(
			"Inferion Launcher shortcut migration deferred: %v",
			err,
		)

		return
	}

	log.Print(
		"Inferion Launcher installed and managed shortcuts checked",
	)
}
