//go:build windows

package main

import (
	"ai-cluster/lifecycle"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

func copyUpdateFile(source, target string) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(
		target,
		os.O_WRONLY|os.O_CREATE|os.O_EXCL,
		0600,
	)
	if err != nil {
		return err
	}
	defer out.Close()

	if _, err := io.Copy(out, in); err != nil {
		return err
	}

	if err := out.Sync(); err != nil {
		return err
	}

	return out.Close()
}

func verifyUpdateBinary(path string, m *UpdateManifest) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	h := sha256.New()

	size, err := io.Copy(
		h,
		io.LimitReader(f, m.Size+1),
	)
	if err != nil {
		return err
	}

	if size != m.Size ||
		hex.EncodeToString(h.Sum(nil)) != m.SHA256 {
		return fmt.Errorf("update binary verification failed")
	}

	return nil
}

func launchUpdateInstaller(
	ctx context.Context,
	staged string,
	m *UpdateManifest,
) error {
	current, err := os.Executable()
	if err != nil {
		return err
	}

	dir, err := os.MkdirTemp(
		filepath.Dir(current),
		".cluster-update-",
	)
	if err != nil {
		return err
	}

	handedOff := false

	defer func() {
		if !handedOff {
			if err := os.RemoveAll(dir); err != nil {
				log.Printf("Installer staging cleanup: %v", err)
			}
		}
	}()

	helper := filepath.Join(dir, "installer.exe")
	candidate := filepath.Join(dir, "candidate.exe")

	if err := copyUpdateFile(current, helper); err != nil {
		return err
	}

	if err := copyUpdateFile(staged, candidate); err != nil {
		return err
	}

	if err := verifyUpdateBinary(candidate, m); err != nil {
		return err
	}

	if err := os.WriteFile(
		filepath.Join(dir, "manifest.json"),
		m.signedEnvelope,
		0600,
	); err != nil {
		return err
	}

	args := []string{
		"--internal-apply-update",
		strconv.Itoa(os.Getpid()),
		filepath.Base(current),
	}

	args = append(args, os.Args[1:]...)

	if err := ctx.Err(); err != nil {
		return err
	}

	cmd := exec.Command(helper, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin

	if err := cmd.Start(); err != nil {
		return err
	}

	deadline := time.Now().Add(20 * time.Second)

	for time.Now().Before(deadline) {
		if _, err := os.Stat(
			filepath.Join(dir, "installer.ready"),
		); err == nil {
			handedOff = true
			return cmd.Process.Release()
		}

		if ctx.Err() != nil {
			break
		}

		time.Sleep(200 * time.Millisecond)
	}

	_ = cmd.Process.Kill()
	_ = cmd.Wait()

	return fmt.Errorf("update installer did not become ready")
}

func handleUpdateMode() bool {
	if len(os.Args) < 2 ||
		os.Args[1] != "--internal-apply-update" {
		return false
	}

	if err := applyWorkerUpdate(); err != nil {
		log.Fatal("Update installer: ", err)
	}

	return true
}

func applyWorkerUpdate() error {
	if len(os.Args) < 4 {
		return fmt.Errorf("invalid installer arguments")
	}

	pid, err := strconv.ParseUint(os.Args[2], 10, 32)
	if err != nil || pid == 0 {
		return fmt.Errorf("invalid parent PID")
	}

	name := os.Args[3]

	if name != filepath.Base(name) ||
		!strings.HasSuffix(strings.ToLower(name), ".exe") {
		return fmt.Errorf("invalid executable name")
	}

	self, err := os.Executable()
	if err != nil {
		return err
	}

	dir := filepath.Dir(self)

	if !strings.HasPrefix(filepath.Base(dir), ".cluster-update-") {
		return fmt.Errorf("invalid installer directory")
	}

	target := filepath.Join(filepath.Dir(dir), name)
	identity, err := lifecycle.InstallationIdentity(
		target,
	)

	if err != nil {
		return err
	}

	releaseGuard, err := lifecycle.AcquireInstallationGuard(
		identity,
	)

	if err != nil {
		return err
	}

	defer releaseGuard()

	intent, err := installerRunIntent()

	if err != nil {
		return err
	}

	candidate := filepath.Join(dir, "candidate.exe")
	backup := filepath.Join(dir, "previous.exe")
	ready := filepath.Join(dir, "worker.ready")

	data, err := os.ReadFile(
		filepath.Join(dir, "manifest.json"),
	)
	if err != nil {
		return err
	}

	m, err := verifyUpdateManifest(data)
	if err != nil {
		return err
	}

	current, err := strconv.ParseUint(releaseSequence, 10, 64)
	if err != nil || m.Sequence <= current {
		return fmt.Errorf("update sequence rejected")
	}

	if err := verifyUpdateBinary(candidate, m); err != nil {
		return err
	}

	handle, err := windows.OpenProcess(
		windows.SYNCHRONIZE,
		false,
		uint32(pid),
	)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(handle)

	if err := os.WriteFile(
		filepath.Join(dir, "installer.ready"),
		[]byte("ready"),
		0600,
	); err != nil {
		return err
	}

	log.Print("Installer waiting for Worker shutdown")

	if err := waitForWorkerExit(handle); err != nil {
		return err
	}

	allowedBeforeReplacement, intentErr := intent.MayStart()

	if intentErr != nil {
		return intentErr
	}

	if !allowedBeforeReplacement {

		log.Print("Update replacement skipped by local Stop intent")

		return markDeferredUpdate(dir, m.Version)
	}

	if err := copyUpdateFile(target, backup); err != nil {
		_ = restartPreviousWorker(target, m.Sequence)
		return err
	}

	if err := replaceUpdateFile(candidate, target); err != nil {
		_ = restartPreviousWorker(target, m.Sequence)
		return err
	}

	allowed, err := intent.MayStart()

	if err != nil || !allowed {
		log.Print(
			"Update activation cancelled by lifecycle policy",
		)

		return restoreStoppedUpdate(
			target, backup, dir, m.Version,
		)
	}

	log.Printf("Starting updated Worker %s", m.Version)

	cmd := exec.Command(target, os.Args[4:]...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	cmd.Env = append(
		os.Environ(),
		"AI_CLUSTER_UPDATE_READY="+ready,
	)

	if err := cmd.Start(); err != nil {
		return rollbackWorker(target, backup, m.Sequence)
	}

	exited := make(chan error, 1)

	go func() {
		exited <- cmd.Wait()
	}()

	timeout := time.NewTimer(300 * time.Second)
	defer timeout.Stop()

	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	for {
		select {
		case err := <-exited:
			log.Printf("Updated Worker exited: %v", err)

			allowed, intentErr := intent.MayStart()

			if intentErr != nil || !allowed {

				return restoreStoppedUpdate(
					target, backup, dir, m.Version,
				)
			}

			return rollbackWorker(
				target, backup, m.Sequence,
			)

		case <-timeout.C:
			log.Print("Updated Worker startup timed out")

			_ = cmd.Process.Kill()
			<-exited

			allowed, intentErr := intent.MayStart()

			if intentErr != nil || !allowed {

				return restoreStoppedUpdate(
					target, backup, dir, m.Version,
				)
			}

			return rollbackWorker(
				target, backup, m.Sequence,
			)

		case <-ticker.C:
			if data, err := os.ReadFile(ready); err == nil &&
				strings.TrimSpace(string(data)) == m.Version {

				allowed, intentErr := intent.MayStart()

				if intentErr != nil || !allowed {

					_ = cmd.Process.Kill()
					<-exited

					return restoreStoppedUpdate(
						target, backup, dir, m.Version,
					)
				}
				if err := os.WriteFile(
					filepath.Join(dir, "installer.completed"),
					[]byte(m.Version),
					0600,
				); err != nil {
					return fmt.Errorf(
						"cannot persist installer completion; previous binary retained: %w",
						err,
					)
				}

				if err := os.Remove(backup); err != nil &&
					!os.IsNotExist(err) {
					log.Printf("Previous binary cleanup: %v", err)
				}

				log.Printf("Update successful: %s", m.Version)
				return nil
			}
		}
	}
}

func restartPreviousWorker(target string, sequence uint64) error {

	intent, err := installerRunIntent()

	if err != nil {
		return err
	}

	allowed, err := intent.MayStart()

	if err != nil {
		return err
	}

	if !allowed {
		log.Print(
			"Previous Worker restored; restart suppressed by local Stop",
		)
		return nil
	}

	cmd := exec.Command(target, os.Args[4:]...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	cmd.Env = append(
		os.Environ(),
		"AI_CLUSTER_UPDATE_READY=",
		fmt.Sprintf("AI_CLUSTER_SKIP_SEQUENCE=%d", sequence),
	)

	if err := cmd.Start(); err != nil {
		return err
	}

	return cmd.Process.Release()
}

func rollbackWorker(
	target, backup string,
	sequence uint64,
) error {

	intent, err := installerRunIntent()

	if err != nil {

		return restoreStoppedUpdate(
			target,
			backup,
			filepath.Dir(backup),
			fmt.Sprintf("sequence-%d", sequence),
		)
	}

	allowed, err := intent.MayStart()

	if err != nil || !allowed {

		return restoreStoppedUpdate(
			target,
			backup,
			filepath.Dir(backup),
			fmt.Sprintf("sequence-%d", sequence),
		)
	}

	if err := persistRejectedUpdate(sequence); err != nil {
		log.Printf("Could not persist rejected update: %v", err)
	}

	log.Print("Rolling back to previous Worker")

	if err := replaceUpdateFile(backup, target); err != nil {
		return err
	}

	return restartPreviousWorker(target, sequence)
}

// Restore the last executable without authorizing
// any process launch or rejecting the signed update.
//
// Preserve the original backup until the restored
// executable has been replaced successfully.
func restoreStoppedUpdate(
	target string,
	backup string,
	dir string,
	version string,
) error {

	restore := filepath.Join(
		dir, "restore-previous.exe",
	)

	if err := os.Remove(restore); err != nil &&
		!os.IsNotExist(err) {

		return err
	}

	if err := copyUpdateFile(
		backup, restore,
	); err != nil {

		return fmt.Errorf(
			"cannot stage previous Worker: %w",
			err,
		)
	}

	if err := replaceUpdateFile(
		restore, target,
	); err != nil {

		return fmt.Errorf(
			"cannot restore previous Worker; backup retained: %w",
			err,
		)
	}

	if err := markDeferredUpdate(
		dir, version,
	); err != nil {

		return err
	}

	log.Print(
		"Previous Worker restored; automatic launch suppressed",
	)

	return nil
}

// Resolve exactly the master identity supplied to the
// original Worker. The installer does not enroll nodes
// or access their credentials.
func installerRunIntent() (*lifecycle.IntentStore, error) {

	master := defaultMaster

	args := os.Args[4:]

	for i := 0; i < len(args); i++ {

		arg := args[i]

		switch {

		case arg == "--":
			i = len(args)

		case arg == "-master" || arg == "--master":

			if i+1 >= len(args) {
				return nil, fmt.Errorf(
					"missing installer master identity",
				)
			}

			i++
			master = args[i]

		case strings.HasPrefix(arg, "-master="):

			master = strings.TrimPrefix(
				arg,
				"-master=",
			)

		case strings.HasPrefix(arg, "--master="):

			master = strings.TrimPrefix(
				arg,
				"--master=",
			)
		}
	}

	parsed, err := url.Parse(master)

	if err != nil {
		return nil, err
	}

	if parsed.Host == "" ||
		(parsed.Scheme != "https" &&
			parsed.Scheme != "http") {

		return nil, fmt.Errorf(
			"invalid installer master identity",
		)
	}

	return lifecycle.UserIntentStore(
		strings.TrimRight(parsed.String(), "/"),
		updateChannel,
	)
}

// Keep the previous executable and staging metadata.
// A deferred update has not passed startup verification
// and must not be advertised as a verified update.
func markDeferredUpdate(
	dir string,
	version string,
) error {

	if err := os.WriteFile(
		filepath.Join(dir, "installer.deferred"),
		[]byte(version),
		0600,
	); err != nil {
		return err
	}

	log.Printf(
		"Update activation deferred: %s",
		version,
	)

	return nil
}
