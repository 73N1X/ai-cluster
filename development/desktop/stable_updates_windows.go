//go:build windows

package main

import (
	"context"
	"sync"
	"time"
)

var stableUpdates = struct {
	mu        sync.RWMutex
	state     stableUpdateState
	lastCheck time.Time
	wake      chan struct{}
}{
	state: stableUpdateState{
		DesktopVersion:  desktopVersion,
		DesktopSequence: desktopReleaseSequence,
	},

	wake: make(chan struct{}, 1),
}

func currentStableUpdateState() stableUpdateState {

	stableUpdates.mu.RLock()
	defer stableUpdates.mu.RUnlock()

	state := stableUpdates.state
	state.Download = currentDesktopDownload()
	return state
}

func (s *DesktopService) CheckForUpdates() bool {

	if s.master != bundledMaster ||
		s.channel != "stable" {

		return false
	}

	stableUpdates.mu.Lock()
	defer stableUpdates.mu.Unlock()

	if stableUpdates.state.Checking ||
		(!stableUpdates.lastCheck.IsZero() &&
			time.Since(stableUpdates.lastCheck) <
				10*time.Second) {

		return false
	}

	select {

	case stableUpdates.wake <- struct{}{}:
		return true

	default:
		return false
	}
}

func checkStableReleases(ctx context.Context) {

	stableUpdates.mu.Lock()
	stableUpdates.state.Checking = true
	stableUpdates.mu.Unlock()

	worker := fetchStableRelease(ctx, "worker")
	desktop := fetchStableRelease(ctx, "desktop")

	now := time.Now()

	stableUpdates.mu.Lock()
	defer stableUpdates.mu.Unlock()

	stableUpdates.lastCheck = now

	stableUpdates.state = stableUpdateState{
		DesktopVersion:  desktopVersion,
		DesktopSequence: desktopReleaseSequence,

		CheckedAt: now.UTC().
			Format(time.RFC3339Nano),

		Worker:  worker,
		Desktop: desktop,
	}
}

func (s *DesktopService) runStableUpdateChecks(
	ctx context.Context,
) {

	if s.master != bundledMaster ||
		s.channel != "stable" {

		return
	}

	go s.runDesktopDownloads(ctx)

	timer := time.NewTimer(0)
	defer timer.Stop()

	for {

		select {

		case <-ctx.Done():
			return

		case <-timer.C:

		case <-stableUpdates.wake:
		}

		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}

		if ctx.Err() != nil {
			return
		}

		checkStableReleases(ctx)

		queueDesktopDownload()

		timer.Reset(5 * time.Minute)
	}
}
