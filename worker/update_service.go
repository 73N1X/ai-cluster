package main

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

const (
	updateCheckInterval = 5 * time.Minute
	updateRetryMin      = 15 * time.Second
	updateRetryMax      = 5 * time.Minute
)

func nextUpdateBackoff(current time.Duration) time.Duration {
	if current < updateRetryMin {
		return updateRetryMin
	}

	if current >= updateRetryMax/2 {
		return updateRetryMax
	}

	return current * 2
}

func runUpdateService(
	ctx context.Context,
	dir string,
	stop context.CancelFunc,
	wake <-chan struct{},
) {
	if runtime.GOOS != "windows" {
		return
	}

	timer := time.NewTimer(15 * time.Second)
	defer timer.Stop()

	var backoff time.Duration

	for {
		select {
		case <-ctx.Done():
			return

		case <-timer.C:
		case <-wake:
		}

		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}

		if ready := os.Getenv("AI_CLUSTER_UPDATE_READY"); ready != "" {
			completed := filepath.Join(
				filepath.Dir(ready),
				"installer.completed",
			)

			data, err := os.ReadFile(completed)

			if err == nil && string(data) == Version {
				_ = os.Unsetenv("AI_CLUSTER_UPDATE_READY")
			} else {
				timer.Reset(5 * time.Second)
				continue
			}
		}

		cleanupCompletedInstallers()

		if !maintenanceGate.TryLock() {
			timer.Reset(2 * time.Second)
			continue
		}

		installed, err := processUpdate(ctx, dir)

		maintenanceGate.Unlock()

		if installed {
			log.Print(
				"Installer ready; shutting down Worker",
			)
			stop()
			return
		}

		if ctx.Err() != nil {
			return
		}

		if err != nil {
			backoff = nextUpdateBackoff(backoff)

			log.Printf(
				"Update attempt failed: %v | Retry in %s",
				err, backoff,
			)

			timer.Reset(backoff)
			continue
		}

		backoff = 0
		if updateChannel == "dev" {
			timer.Reset(30 * time.Second)
		} else {
			timer.Reset(updateCheckInterval)
		}
	}
}

func processUpdate(
	ctx context.Context,
	dir string,
) (bool, error) {
	manifest, err := checkForUpdate(ctx)
	if err != nil {
		return false, err
	}

	if manifest == nil {
		return false, nil
	}

	if isUpdateRejected(dir, manifest.Sequence) {
		return false, nil
	}

	log.Printf(
		"New update available: %s (sequence %d)",
		manifest.Version,
		manifest.Sequence,
	)

	path, err := downloadUpdate(
		ctx,
		manifest,
		filepath.Join(dir, "updates", updateChannel),
	)

	if err != nil {
		return false, err
	}

	log.Printf("Update downloaded and verified: %s", path)

	defer func() {
		if err := os.Remove(path); err != nil &&
			!os.IsNotExist(err) {
			log.Printf("Update staging cleanup: %v", err)
		}
	}()

	if err := ctx.Err(); err != nil {
		return false, err
	}

	if err := drainInferenceManagers(); err != nil {
		return false, err
	}

	if err := ctx.Err(); err != nil {
		return false, err
	}

	workerUpdateInstalling.Store(true)
	if err := launchUpdateInstaller(ctx, path, manifest); err != nil {
		workerUpdateInstalling.Store(false)
		return false, err
	}

	return true, nil
}
