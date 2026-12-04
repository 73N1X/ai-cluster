//go:build windows

package main

import (
	"ai-cluster/lifecycle"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

const bundledMaster = "https://clusternode.prestapp.xyz"
const bundledChannel = "stable"

// Reuse the exact Worker source for the instance check, without duplicating its hash formula.
// The check briefly acquires/releases the instance guard; the child owns the authoritative guard.
func existingWorker(master string) (bool, error) {
	release, err := acquireWorkerInstance(master)

	if errors.Is(err, errWorkerAlreadyRunning) {
		return true, nil
	}

	if err != nil {
		return false, err
	}
	release()
	return false, nil
}

const desktopInstanceIdentity = "inferion-desktop-stable-local-ui"

// Only check for an existing credential. Desktop never reads or decrypts it.
func enrolledWorker(master string) (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	dir = filepath.Join(dir, "InferionStable")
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
func (s *DesktopService) StartWorker() string {
	s.operationMu.Lock()
	defer s.operationMu.Unlock()
	return s.startWorker("", true)
}

func (s *DesktopService) startWorkerAutomatically() string {
	s.operationMu.Lock()
	defer s.operationMu.Unlock()

	prefs, _ := s.preferences.snapshot()

	if !prefs.StartWorkerAutomatically {
		return "Automatic Worker startup disabled in settings."
	}

	return s.startWorker("", false)
}

func (s *DesktopService) EnrollWorker(code string) string {
	code = strings.ToLower(strings.TrimSpace(code))
	b, err := hex.DecodeString(code)
	if err != nil || len(b) != 32 {
		return "Invalid invitation format."
	}
	s.operationMu.Lock()
	defer s.operationMu.Unlock()
	return s.startWorker(code, true)
}

func (s *DesktopService) startWorker(code string, explicit bool) (message string) {
	s.launchMu.Lock()
	defer s.launchMu.Unlock()
	defer func() { s.mu.Lock(); s.launchMessage = message; s.mu.Unlock() }()
	if s.master != bundledMaster || s.channel != bundledChannel {
		return "This installation is stable-only; the Worker identity does not match."
	}
	exe, err := os.Executable()

	if err != nil {
		return "Cannot locate Desktop installation."
	}

	worker := filepath.Join(
		filepath.Dir(exe),
		"InferionWorker.exe",
	)

	identity, err := lifecycle.InstallationIdentity(
		worker,
	)

	if err != nil {
		return "Cannot identify Worker installation."
	}

	releaseGuard, err := lifecycle.AcquireInstallationGuard(
		identity,
	)

	if err != nil {
		return "Worker installation or launch is in progress."
	}

	defer releaseGuard()

	intent, err := lifecycle.UserIntentStore(
		s.master,
		s.channel,
	)

	if err != nil {
		return "Cannot locate Worker lifecycle state."
	}

	if !explicit {
		if err := lifecycle.PrepareLaunch(
			intent, false,
		); err != nil {
			return "Automatic Worker startup disabled by local lifecycle policy."
		}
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
	// Production identity, caches and credentials use an independent data directory.
	// Do not run both engines simultaneously on the same GPU.
	config, err := os.UserConfigDir()
	if err != nil {
		return "Cannot locate user configuration."
	}
	if running, err := existingWorker(bundledMaster + "/dev"); err != nil || running {
		return "DEV Worker is running or its guard is unavailable."
	}
	dir, err := enrolledWorker(s.master)
	if err == nil && code != "" {
		return "Already enrolled. Start the existing Worker instead."
	}
	if err != nil {
		if !os.IsNotExist(err) {
			return "Local identity or credential is unreadable. Contact support."
		}
		if code == "" {
			return "Create a Worker invitation in your web dashboard, then enter it here."
		}
		dir = filepath.Join(config, "InferionStable")
	}

	info, err := os.Stat(worker)
	if err != nil || !info.Mode().IsRegular() {
		return "Bundled InferionWorker.exe is missing. Reinstall using Inferion Setup."
	}
	// Invitation is passed only through stdin; do not log it or persist it in Desktop.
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
	if code != "" {
		cmd.Stdin = strings.NewReader(code + "\n")
	}
	cmd.Stdout, cmd.Stderr = output, output
	// CREATE_NO_WINDOW: console subsystem executable with no visible console.
	// Do not use CommandContext; closing Desktop must not terminate the Worker.
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	wasStopped, err := intent.Stopped()

	if err != nil {
		_ = output.Close()
		return "Cannot read Worker lifecycle state."
	}

	if err := lifecycle.PrepareLaunch(
		intent, explicit,
	); err != nil {
		_ = output.Close()
		return "Worker launch rejected by lifecycle policy."
	}

	if err := cmd.Start(); err != nil {

		if explicit && wasStopped {
			if restoreErr := intent.SetStopped(true); restoreErr != nil {
				_ = output.Close()
				return "Worker launch failed and previous Stop intent could not be restored."
			}
		}
		_ = output.Close()
		return "Worker failed to start. See the local Worker logs."
	}
	s.launchAttempted = true
	go func() {
		err := cmd.Wait()
		_ = output.Close()
		s.launchMu.Lock()
		defer s.launchMu.Unlock()
		s.launchAttempted = false
		s.mu.Lock()
		defer s.mu.Unlock()
		if err != nil {
			s.launchMessage = "Worker exited. Check local logs and retry only after any update finishes."
		} else {
			s.launchMessage = "Worker exited. Check status and logs before restarting."
		}
	}()
	return "Worker launch requested. Waiting for authenticated IPC. Logs: InferionStable/desktop-logs."
}
