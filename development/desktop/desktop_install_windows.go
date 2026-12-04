//go:build windows

package main

import (
	"ai-cluster/desktopupdate"
	"ai-cluster/lifecycle"
	"crypto/sha256"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/windows"
)

const desktopInstallMode = "--internal-desktop-apply"

const desktopReadyEnv = "INFERION_DESKTOP_UPDATE_READY"

var desktopReadyPath string
var desktopReadyOnce sync.Once

func managedDesktopTarget() (string, error) {

	base := os.Getenv("LOCALAPPDATA")

	if base == "" || !filepath.IsAbs(base) {
		return "", fmt.Errorf("LOCALAPPDATA unavailable")
	}

	return filepath.Join(
		base,
		"Inferion",
		"Stable",
		"InferionDesktop.exe",
	), nil
}

func isManagedDesktop() bool {

	current, err := os.Executable()

	if err != nil {
		return false
	}

	target, err := managedDesktopTarget()

	return err == nil &&
		strings.EqualFold(
			filepath.Clean(current),
			filepath.Clean(target),
		)
}

func desktopInstalledSequence() (uint64, error) {

	return strconv.ParseUint(
		desktopReleaseSequence, 10, 64,
	)
}

func copyDesktopFile(source, target string) error {

	input, err := os.Open(source)

	if err != nil {
		return err
	}

	defer input.Close()

	output, err := os.OpenFile(
		target,
		os.O_CREATE|os.O_EXCL|os.O_WRONLY,
		0600,
	)

	if err != nil {
		return err
	}

	if _, err := io.Copy(output, input); err != nil {

		output.Close()
		os.Remove(target)

		return err
	}

	if err := output.Sync(); err != nil {

		output.Close()
		os.Remove(target)

		return err
	}

	return output.Close()
}

func desktopFileDigest(path string) (
	[sha256.Size]byte, error,
) {

	var digest [sha256.Size]byte

	f, err := os.Open(path)

	if err != nil {
		return digest, err
	}

	defer f.Close()

	hash := sha256.New()

	size, err := io.Copy(
		hash,
		io.LimitReader(f, 256*1024*1024+1),
	)

	if err != nil {
		return digest, err
	}

	if size <= 0 || size > 256*1024*1024 {
		return digest, fmt.Errorf(
			"invalid executable size",
		)
	}

	copy(digest[:], hash.Sum(nil))

	return digest, nil
}

func replaceDesktopFile(source, target string) error {

	from, err := windows.UTF16PtrFromString(source)

	if err != nil {
		return err
	}

	to, err := windows.UTF16PtrFromString(target)

	if err != nil {
		return err
	}

	return windows.MoveFileEx(
		from,
		to,
		windows.MOVEFILE_REPLACE_EXISTING|
			windows.MOVEFILE_WRITE_THROUGH,
	)
}

func readDesktopInstallerManifest(
	directory string,
) (desktopupdate.Manifest, error) {

	var empty desktopupdate.Manifest

	path := filepath.Join(directory, "manifest.json")

	file, err := os.Open(path)

	if err != nil {
		return empty, err
	}

	defer file.Close()

	raw, err := io.ReadAll(
		io.LimitReader(file, 65537),
	)

	if err != nil {
		return empty, err
	}

	key, err := stableSigningKey()

	if err != nil {
		return empty, err
	}

	return desktopupdate.VerifyManifest(raw, key)
}

func desktopRejectedPath(
	root string,
	sequence uint64,
) string {

	return filepath.Join(
		root,
		fmt.Sprintf("rejected-%d", sequence),
	)
}

func desktopSequenceRejected(
	root string,
	sequence uint64,
) bool {

	_, err := os.Lstat(
		desktopRejectedPath(root, sequence),
	)

	// Unexpected filesystem failures are treated
	// conservatively rather than authorizing an install.
	return err == nil || !os.IsNotExist(err)
}

func pendingDesktopInstall() (
	*desktopupdate.PendingRelease, error,
) {

	if !isManagedDesktop() {

		return nil, fmt.Errorf(
			"Desktop is not running from the managed Stable installation",
		)
	}

	installed, err := desktopInstalledSequence()

	if err != nil {
		return nil, err
	}

	key, err := stableSigningKey()

	if err != nil {
		return nil, err
	}

	root, err := desktopStagingDirectory()

	if err != nil {
		return nil, err
	}

	pending, err := desktopupdate.FindPending(
		root, installed, key,
	)

	if err != nil || pending == nil {
		return pending, err
	}

	if desktopSequenceRejected(
		root, pending.Manifest.Sequence,
	) {

		return nil, fmt.Errorf(
			"Desktop release previously rejected; waiting for a newer release",
		)
	}

	return pending, nil
}

// Start an independent helper while Desktop is still running.
// The helper must acquire the installation guard and open a
// handle to this exact process before acknowledging readiness.
func prepareDesktopInstaller(
	pending *desktopupdate.PendingRelease,
) error {

	if pending == nil {
		return fmt.Errorf("no verified Desktop update")
	}

	target, err := managedDesktopTarget()

	if err != nil {
		return err
	}

	if !isManagedDesktop() {
		return fmt.Errorf("unmanaged Desktop installation")
	}

	dir, err := os.MkdirTemp(
		filepath.Dir(target),
		".desktop-install-",
	)

	if err != nil {
		return err
	}

	handedOff := false

	defer func() {

		if !handedOff {
			_ = os.RemoveAll(dir)
		}
	}()

	helper := filepath.Join(dir, "helper.exe")
	candidate := filepath.Join(dir, "candidate.exe")

	if err := copyDesktopFile(
		target, helper,
	); err != nil {

		return err
	}

	if err := copyDesktopFile(
		pending.Binary, candidate,
	); err != nil {

		return err
	}

	if err := copyDesktopFile(
		filepath.Join(pending.Directory, "manifest.json"),
		filepath.Join(dir, "manifest.json"),
	); err != nil {

		return err
	}

	manifest, err := readDesktopInstallerManifest(dir)

	if err != nil || manifest != pending.Manifest {

		return fmt.Errorf(
			"Desktop installer manifest changed",
		)
	}

	if err := desktopupdate.VerifyBinary(
		candidate, manifest,
	); err != nil {

		return err
	}

	cmd := exec.Command(
		helper,
		desktopInstallMode,
		strconv.Itoa(os.Getpid()),
	)

	if err := cmd.Start(); err != nil {
		return err
	}

	exited := make(chan error, 1)

	go func() {
		exited <- cmd.Wait()
	}()

	deadline := time.NewTimer(20 * time.Second)
	defer deadline.Stop()

	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()

	for {

		select {

		case err := <-exited:

			return fmt.Errorf(
				"Desktop installer exited before readiness: %v",
				err,
			)

		case <-deadline.C:

			_ = cmd.Process.Kill()

			select {
			case <-exited:
			case <-time.After(5 * time.Second):
				handedOff = true
			}

			return fmt.Errorf(
				"Desktop installer readiness timed out",
			)

		case <-ticker.C:

			data, err := os.ReadFile(
				filepath.Join(dir, "installer.ready"),
			)

			if err == nil &&
				string(data) == manifest.Version {

				handedOff = true
				return nil
			}
		}
	}
}

func (s *DesktopService) InstallDesktopUpdate() string {

	s.operationMu.Lock()
	defer s.operationMu.Unlock()

	if s.master != bundledMaster ||
		s.channel != "stable" {

		return "Stable Desktop installation unavailable."
	}

	pending, err := pendingDesktopInstall()

	if err != nil {
		return err.Error()
	}

	if pending == nil {
		return "No verified Desktop update is ready."
	}

	if err := prepareDesktopInstaller(pending); err != nil {
		return err.Error()
	}

	setDesktopDownload(desktopDownloadState{
		Status:     "installing",
		Version:    pending.Manifest.Version,
		Downloaded: pending.Manifest.Size,
		Total:      pending.Manifest.Size,
	})

	// Allow the Wails response to reach the frontend.
	// Do not invoke ExitAll or StopWorker.
	time.AfterFunc(
		300*time.Millisecond,
		s.ExitDesktop,
	)

	return "Installing Desktop update. Worker will remain running."
}

func maybeInstallDesktopOnStartup() bool {

	if !isManagedDesktop() || desktopReadyPath != "" {
		return false
	}

	pending, err := pendingDesktopInstall()

	if err != nil || pending == nil {
		return false
	}

	if err := prepareDesktopInstaller(pending); err != nil {

		log.Printf("Pending Desktop update: %v", err)
		return false
	}

	return true
}

func validDesktopHelperDirectory(
	directory, target string,
) bool {

	return strings.EqualFold(
		filepath.Dir(directory),
		filepath.Dir(target),
	) &&
		strings.HasPrefix(
			filepath.Base(directory),
			".desktop-install-",
		)
}

// An updated Desktop receives a private readiness location.
// Validate the signed candidate before accepting the handoff.
func initializeDesktopHandoff() {

	ready := os.Getenv(desktopReadyEnv)

	_ = os.Unsetenv(desktopReadyEnv)

	if ready == "" ||
		filepath.Base(ready) != "desktop.ready" ||
		!filepath.IsAbs(ready) ||
		!isManagedDesktop() {

		return
	}

	target, err := managedDesktopTarget()

	if err != nil {
		return
	}

	directory := filepath.Dir(ready)

	if !validDesktopHelperDirectory(
		directory, target,
	) {

		return
	}

	manifest, err := readDesktopInstallerManifest(directory)

	if err != nil {
		return
	}

	installed, err := desktopInstalledSequence()

	if err != nil ||
		manifest.Sequence != installed ||
		manifest.Version != desktopVersion {

		return
	}

	if err := desktopupdate.VerifyBinary(
		target, manifest,
	); err != nil {

		return
	}

	desktopReadyPath = ready
}

// Called from GetState, proving that the frontend is
// executing and the native Wails service is accessible.
func acknowledgeDesktopStartup() {

	if desktopReadyPath == "" {
		return
	}

	desktopReadyOnce.Do(func() {

		if err := os.WriteFile(
			desktopReadyPath,
			[]byte(desktopReleaseSequence),
			0600,
		); err != nil {

			log.Printf(
				"Desktop startup acknowledgement: %v",
				err,
			)
		}
	})
}

func acquireDesktopStartupGuard() (func(), error) {

	// The authorized candidate is started by the helper
	// while it owns the installation guard.
	if desktopReadyPath != "" || !isManagedDesktop() {

		return func() {}, nil
	}

	target, err := managedDesktopTarget()

	if err != nil {
		return nil, err
	}

	identity, err := lifecycle.InstallationIdentity(target)

	if err != nil {
		return nil, err
	}

	return lifecycle.AcquireInstallationGuard(identity)
}

func handleDesktopInstallMode() bool {

	if len(os.Args) < 2 ||
		os.Args[1] != desktopInstallMode {

		return false
	}

	if err := applyDesktopUpdate(); err != nil {

		log.Printf("Desktop update installer: %v", err)
		os.Exit(1)
	}

	return true
}

func launchDesktopProcess(
	target, ready string,
) (*exec.Cmd, error) {

	cmd := exec.Command(target)

	// Do not propagate an inherited readiness path.
	for _, value := range os.Environ() {

		if !strings.HasPrefix(
			strings.ToUpper(value),
			desktopReadyEnv+"=",
		) {

			cmd.Env = append(cmd.Env, value)
		}
	}

	if ready != "" {

		cmd.Env = append(
			cmd.Env,
			desktopReadyEnv+"="+ready,
		)
	}

	if err := cmd.Start(); err != nil {

		return nil, err
	}

	return cmd, nil
}

func applyDesktopUpdate() error {

	if len(os.Args) != 3 {
		return fmt.Errorf("invalid installer arguments")
	}

	pid, err := strconv.ParseUint(
		os.Args[2], 10, 32,
	)

	if err != nil || pid == 0 {
		return fmt.Errorf("invalid Desktop parent")
	}

	target, err := managedDesktopTarget()

	if err != nil {
		return err
	}

	self, err := os.Executable()

	if err != nil {
		return err
	}

	dir := filepath.Dir(self)

	if filepath.Base(self) != "helper.exe" ||
		!validDesktopHelperDirectory(dir, target) {

		return fmt.Errorf("invalid Desktop installer location")
	}

	logFile, err := os.OpenFile(
		filepath.Join(dir, "installer.log"),
		os.O_CREATE|os.O_WRONLY|os.O_APPEND,
		0600,
	)

	if err != nil {
		return err
	}

	defer logFile.Close()

	log.SetOutput(logFile)

	identity, err := lifecycle.InstallationIdentity(target)

	if err != nil {
		return err
	}

	releaseGuard, err :=
		lifecycle.AcquireInstallationGuard(identity)

	if err != nil {
		return err
	}

	guardHeld := true

	unlock := func() {

		if guardHeld {
			releaseGuard()
			guardHeld = false
		}
	}

	defer unlock()

	manifest, err := readDesktopInstallerManifest(dir)

	if err != nil {
		return err
	}

	installed, err := desktopInstalledSequence()

	if err != nil || manifest.Sequence <= installed {
		return fmt.Errorf("Desktop update sequence rejected")
	}

	stagingRoot := filepath.Join(
		filepath.Dir(target),
		".desktop-updates",
	)

	if desktopSequenceRejected(
		stagingRoot, manifest.Sequence,
	) {

		return fmt.Errorf("Desktop release previously rejected")
	}

	candidate := filepath.Join(dir, "candidate.exe")
	backup := filepath.Join(dir, "previous.exe")
	ready := filepath.Join(dir, "desktop.ready")

	if err := desktopupdate.VerifyBinary(
		candidate, manifest,
	); err != nil {

		return err
	}

	helperDigest, err := desktopFileDigest(self)

	if err != nil {
		return err
	}

	targetDigest, err := desktopFileDigest(target)

	if err != nil || helperDigest != targetDigest {

		return fmt.Errorf(
			"Desktop executable changed before installation",
		)
	}

	// Verify the actual image associated with the PID.
	parent, err := windows.OpenProcess(
		windows.SYNCHRONIZE|
			windows.PROCESS_QUERY_LIMITED_INFORMATION,
		false,
		uint32(pid),
	)

	if err != nil {
		return err
	}

	defer windows.CloseHandle(parent)

	image := make([]uint16, 32768)
	length := uint32(len(image))

	if err := windows.QueryFullProcessImageName(
		parent, 0, &image[0], &length,
	); err != nil {

		return err
	}

	if !strings.EqualFold(
		windows.UTF16ToString(image[:length]),
		target,
	) {

		return fmt.Errorf("Desktop parent image mismatch")
	}

	// The original Desktop may now exit safely.
	if err := os.WriteFile(
		filepath.Join(dir, "installer.ready"),
		[]byte(manifest.Version),
		0600,
	); err != nil {

		return err
	}

	splash := newNativeUpdateSplash(nil)
	defer splash.close()

	splash.update(
		"Preparing installation...",
		"Waiting for Inferion Desktop to close",
		0, 0,
	)

	event, err := windows.WaitForSingleObject(
		parent, 60000,
	)

	if err != nil || event != windows.WAIT_OBJECT_0 {
		return fmt.Errorf("Desktop shutdown not confirmed")
	}

	// Prevent another Desktop instance from starting
	// while the executable is being replaced.
	releaseInstance, err := acquireWorkerInstance(
		desktopInstanceIdentity,
	)

	if err != nil {
		return err
	}

	instanceHeld := true

	release := func() {

		if instanceHeld {
			releaseInstance()
			instanceHeld = false
		}
	}

	defer release()

	targetDigest, err = desktopFileDigest(target)

	if err != nil || targetDigest != helperDigest {

		return fmt.Errorf(
			"Desktop target changed during shutdown",
		)
	}

	if err := desktopupdate.VerifyBinary(
		candidate, manifest,
	); err != nil {

		return err
	}

	if err := copyDesktopFile(
		target, backup,
	); err != nil {

		return err
	}

	splash.update(
		"Installing update...",
		"Replacing verified Desktop executable",
		0, 0,
	)

	if err := replaceDesktopFile(
		candidate, target,
	); err != nil {

		release()
		unlock()

		if previous, startErr :=
			launchDesktopProcess(target, ""); startErr == nil {

			_ = previous.Process.Release()
		}

		return err
	}

	// Keep the installation guard, but let the verified
	// candidate acquire the normal Desktop instance guard.
	release()

	restore := func(reason string) error {

		splash.update(
			"Recovering previous version...",
			"Desktop startup validation failed",
			0, 0,
		)

		log.Print("Desktop rollback: ", reason)

		releaseRollback, err := acquireWorkerInstance(
			desktopInstanceIdentity,
		)

		if err != nil {

			return fmt.Errorf(
				"Desktop still running; backup retained at %s",
				backup,
			)
		}

		defer releaseRollback()

		restorePath := filepath.Join(
			dir, "restore.exe",
		)

		if err := copyDesktopFile(
			backup, restorePath,
		); err != nil {

			return err
		}

		if err := replaceDesktopFile(
			restorePath, target,
		); err != nil {

			return err
		}

		if err := os.WriteFile(
			desktopRejectedPath(
				stagingRoot, manifest.Sequence,
			),
			[]byte(manifest.Version),
			0600,
		); err != nil {

			return fmt.Errorf(
				"Previous Desktop restored; unable to persist rejected release: %w",
				err,
			)
		}

		if err := os.WriteFile(
			filepath.Join(dir, "installer.rolledback"),
			[]byte(reason),
			0600,
		); err != nil {

			log.Print("Rollback record: ", err)
		}

		return nil
	}

	restartPrevious := func(reason string) error {

		if err := restore(reason); err != nil {
			return err
		}

		unlock()

		previous, err := launchDesktopProcess(
			target, "",
		)

		if err != nil {
			return err
		}

		return previous.Process.Release()
	}

	splash.update(
		"Launching Inferion...",
		"Waiting for Desktop startup confirmation",
		0, 0,
	)

	cmd, err := launchDesktopProcess(target, ready)

	if err != nil {
		return restartPrevious("candidate launch failed")
	}

	exited := make(chan error, 1)

	go func() {
		exited <- cmd.Wait()
	}()

	timeout := time.NewTimer(120 * time.Second)
	defer timeout.Stop()

	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	for {

		select {

		case err := <-exited:

			return restartPrevious(
				fmt.Sprintf(
					"candidate exited before frontend readiness: %v",
					err,
				),
			)

		case <-timeout.C:

			// Only the process launched by this helper
			// can be stopped here. Never terminate Worker.
			if err := cmd.Process.Kill(); err != nil {

				select {
				case <-exited:
				default:
					return fmt.Errorf(
						"cannot stop candidate; backup retained: %w",
						err,
					)
				}

			} else {

				select {
				case <-exited:
				case <-time.After(15 * time.Second):

					return fmt.Errorf(
						"candidate shutdown not confirmed; backup retained",
					)
				}
			}

			return restartPrevious(
				"candidate frontend readiness timed out",
			)

		case <-ticker.C:

			data, err := os.ReadFile(ready)

			if err != nil ||
				string(data) != strconv.FormatUint(
					manifest.Sequence, 10,
				) {

				continue
			}

			select {

			case err := <-exited:

				return restartPrevious(
					fmt.Sprintf(
						"candidate exited during readiness: %v",
						err,
					),
				)

			default:
			}

			if err := os.WriteFile(
				filepath.Join(dir, "installer.completed"),
				[]byte(manifest.Version),
				0600,
			); err != nil {

				return fmt.Errorf(
					"Desktop started; backup retained because completion could not be saved: %w",
					err,
				)
			}

			log.Printf(
				"Desktop update successful: %s",
				manifest.Version,
			)

			// Retain previous.exe for recovery.
			// Cleanup will be handled separately.
			return nil
		}
	}
}
