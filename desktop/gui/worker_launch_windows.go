//go:build windows

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

const bundledMaster = "https://clusternode.prestapp.xyz/dev"
const bundledChannel = "dev"

// Reuse the exact Worker source for the instance check, without duplicating its hash formula.
// The check briefly acquires/releases the instance guard; the child owns the authoritative guard.
func existingWorker(master string) (bool, error) {
	release, err := acquireWorkerInstance(master)
	if err != nil {
		return false, err
	}
	release()
	return false, nil
}

const desktopInstanceIdentity = "inferion-desktop-dev-local-ui"

// Only check for an existing credential. Desktop never reads or decrypts it.
func enrolledWorker(master string) (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	dir = filepath.Join(dir, "AICluster")
	info, err := os.Stat(filepath.Join(dir, "node.id"))
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() > 128 {
		return "", fmt.Errorf("invalid node identity")
	}
	raw, err := os.ReadFile(filepath.Join(dir, "node.id"))
	if err != nil {
		return "", err
	}
	id := strings.TrimSpace(string(raw))
	b, err := hex.DecodeString(id)
	if err != nil || len(b) != 16 {
		return "", fmt.Errorf("invalid node identity")
	}
	sum := sha256.Sum256([]byte(master + "\n" + id))
	info, err = os.Stat(filepath.Join(dir, fmt.Sprintf("credential-%x.bin", sum)))
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return "", fmt.Errorf("invalid credential file")
	}
	return dir, nil
}

// Explicit user action only; no kill, restart loop, updater replacement or enrollment.
func (s *DesktopService) StartWorker() (message string) {
	s.launchMu.Lock()
	defer s.launchMu.Unlock()
	defer func() { s.mu.Lock(); s.launchMessage = message; s.mu.Unlock() }()
	if s.master != bundledMaster || s.channel != bundledChannel {
		return "This installation is DEV-only; the Worker identity does not match."
	}
	if s.GetState().IPCConnected {
		return "Worker is already connected."
	}
	running, err := existingWorker(s.master)
	if err != nil {
		return "Worker already running or instance guard unavailable. No process was started."
	}
	if running {
		return "A Worker already runs for this master. Wait for IPC or close the old console Worker gracefully when idle."
	}
	if s.launchAttempted {
		return "Worker launch was already requested in this Desktop session. Check its logs before reopening Desktop to retry."
	}
	dir, err := enrolledWorker(s.master)
	if err != nil {
		return "No usable existing node identity/credential file. First-time enrollment from Desktop is not enabled in this build."
	}
	exe, err := os.Executable()
	if err != nil {
		return "Cannot locate the Desktop installation."
	}
	worker := filepath.Join(filepath.Dir(exe), "InferionWorker.exe")
	info, err := os.Stat(worker)
	if err != nil || !info.Mode().IsRegular() {
		return "Bundled InferionWorker.exe is missing. Reinstall using Inferion Setup."
	}
	// Per-launch log file; never send credentials or invitations over the bridge.
	logs := filepath.Join(dir, "desktop-logs")
	if err := os.MkdirAll(logs, 0700); err != nil {
		return "Cannot create the local Worker log directory."
	}
	output, err := os.CreateTemp(logs, "worker-*.log")
	if err != nil {
		return "Cannot open the local Worker log."
	}
	cmd := exec.Command(worker, "-master", s.master)
	cmd.Dir = filepath.Dir(worker)
	cmd.Stdout, cmd.Stderr = output, output
	// CREATE_NO_WINDOW: console subsystem executable with no visible console.
	// Do not use CommandContext; closing Desktop must not terminate the Worker.
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	if err := cmd.Start(); err != nil {
		_ = output.Close()
		return "Worker failed to start. See the local Worker logs."
	}
	s.launchAttempted = true
	go func() { _ = cmd.Wait(); _ = output.Close() }()
	return "Worker launch requested. Waiting for authenticated IPC. Logs: AICluster/desktop-logs."
}
