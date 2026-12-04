//go:build windows

package main

import (
	"ai-cluster/ipc"
	"time"
)

type unifiedDownloadState struct {
	Worker     *ipc.OperationsSnapshot `json:"worker,omitempty"`
	Desktop    desktopDownloadState    `json:"desktop"`
	MeasuredAt string                  `json:"measured_at"`
}

func (s *DesktopService) GetUnifiedDownloads() unifiedDownloadState {

	now := time.Now()

	result := unifiedDownloadState{
		Desktop:    currentDesktopDownload(),
		MeasuredAt: now.UTC().Format(time.RFC3339Nano),
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	if !s.state.IPCConnected ||
		s.state.Snapshot == nil {

		return result
	}

	operations := s.state.Snapshot.Operations

	if operations == nil {
		return result
	}

	measured, err := time.Parse(
		time.RFC3339Nano,
		operations.MeasuredAt,
	)

	if err != nil ||
		measured.After(now) ||
		now.Sub(measured) > 15*time.Second {

		return result
	}

	result.Worker = operations

	return result
}
