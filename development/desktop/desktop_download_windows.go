//go:build windows

package main

import (
	"ai-cluster/desktopupdate"
	"context"
	"os"
	"path/filepath"
	"strconv"
	"sync"
)

var desktopDownloads = struct {
	mu    sync.RWMutex
	state desktopDownloadState
	wake  chan struct{}
}{
	state: desktopDownloadState{
		Status: "idle",
	},
	wake: make(chan struct{}, 1),
}

func currentDesktopDownload() desktopDownloadState {

	desktopDownloads.mu.RLock()
	defer desktopDownloads.mu.RUnlock()

	return desktopDownloads.state
}

func setDesktopDownload(next desktopDownloadState) {

	desktopDownloads.mu.Lock()
	defer desktopDownloads.mu.Unlock()

	desktopDownloads.state = next
}

func queueDesktopDownload() bool {

	select {

	case desktopDownloads.wake <- struct{}{}:
		return true

	default:
		return false
	}
}

func (s *DesktopService) DownloadDesktopUpdate() bool {

	if s.master != bundledMaster ||
		s.channel != "stable" {

		return false
	}

	return queueDesktopDownload()
}

func desktopStagingDirectory() (string, error) {

	executable, err := os.Executable()

	if err != nil {
		return "", err
	}

	return filepath.Join(
		filepath.Dir(executable),
		".desktop-updates",
	), nil
}

func readyDesktopDownload(
	pending *desktopupdate.PendingRelease,
) {

	root := filepath.Dir(pending.Directory)

	if desktopSequenceRejected(
		root, pending.Manifest.Sequence,
	) {

		setDesktopDownload(desktopDownloadState{
			Status:  "error",
			Version: pending.Manifest.Version,
			Error:   "This Desktop release failed startup validation. Waiting for a newer release.",
		})

		return
	}

	setDesktopDownload(desktopDownloadState{
		Status:     "ready",
		Version:    pending.Manifest.Version,
		Downloaded: pending.Manifest.Size,
		Total:      pending.Manifest.Size,
	})
}

func (s *DesktopService) runDesktopDownloads(
	ctx context.Context,
) {

	if s.master != bundledMaster ||
		s.channel != "stable" {

		return
	}

	installed, err := strconv.ParseUint(
		desktopReleaseSequence, 10, 64,
	)

	if err != nil {
		return
	}

	key, err := stableSigningKey()

	if err != nil {
		setDesktopDownload(desktopDownloadState{
			Status: "error",
			Error:  "Desktop signing key unavailable",
		})
		return
	}

	directory, err := desktopStagingDirectory()

	if err != nil {
		setDesktopDownload(desktopDownloadState{
			Status: "error",
			Error:  "Desktop staging path unavailable",
		})
		return
	}

	// Recover staged downloads after an ordinary restart.
	if pending, err := desktopupdate.FindPending(
		directory, installed, key,
	); err == nil && pending != nil {

		readyDesktopDownload(pending)
	}

	for {

		select {

		case <-ctx.Done():
			return

		case <-desktopDownloads.wake:
		}

		if ctx.Err() != nil {
			return
		}

		previous, _ := desktopupdate.FindPending(
			directory, installed, key,
		)

		setDesktopDownload(desktopDownloadState{
			Status: "checking",
		})

		pending, err := desktopupdate.Stage(
			ctx,
			directory,
			installed,
			key,

			func(downloaded, total int64) {

				setDesktopDownload(desktopDownloadState{
					Status:     "downloading",
					Downloaded: downloaded,
					Total:      total,
				})
			},
		)

		if ctx.Err() != nil {
			return
		}

		if err != nil {

			// Do not discard a previously verified download
			// just because the next network request failed.
			if previous != nil {

				readyDesktopDownload(previous)

			} else {

				setDesktopDownload(desktopDownloadState{
					Status: "error",
					Error:  err.Error(),
				})
			}

			continue
		}

		if pending == nil {

			setDesktopDownload(desktopDownloadState{
				Status: "up_to_date",
			})

			continue
		}

		readyDesktopDownload(pending)
	}
}
