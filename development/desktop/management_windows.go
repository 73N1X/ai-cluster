//go:build windows

package main

import (
	"ai-cluster/ipc"
	"ai-cluster/lifecycle"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/sys/windows"
)

func (s *DesktopService) managementCall(
	ctx context.Context,
	method string,
	params any,
) (ipc.ManagementResult, error) {

	s.ipcMu.Lock()
	defer s.ipcMu.Unlock()

	var result ipc.ManagementResult

	if err := ctx.Err(); err != nil {
		return result, err
	}

	key, err := ipc.LoadSessionKey(s.master, s.channel)
	if err != nil {
		return result, err
	}

	defer clear(key)

	name, err := ipc.PipeName(s.master, s.channel)
	if err != nil {
		return result, err
	}

	conn, err := ipc.DialPipeContext(ctx, name)
	if err != nil {
		return result, err
	}

	defer conn.Close()

	client, err := ipc.NewClient(conn, key)
	clear(key)

	if err != nil {
		return result, err
	}

	defer client.Close()

	var info ipc.ProtocolInfo

	if err := client.Call(
		ctx, ipc.MethodGetProtocolInfo, nil, &info,
	); err != nil {
		return result, err
	}

	if info.IPCVersion != ipc.ProtocolVersion ||
		info.Master != s.master ||
		info.Channel != s.channel {
		return result, fmt.Errorf("Worker identity mismatch")
	}

	if err := client.Call(ctx, method, params, &result); err != nil {
		return result, err
	}

	return result, nil
}

func (s *DesktopService) requestManagement(
	method string,
	params any,
) string {

	s.operationMu.Lock()
	defer s.operationMu.Unlock()

	ctx, cancel := context.WithTimeout(
		context.Background(),
		8*time.Second,
	)

	defer cancel()

	result, err := s.managementCall(ctx, method, params)

	if err != nil {
		return fmt.Sprintf("Worker request failed: %v", err)
	}

	if !result.Accepted {
		return "Worker rejected the request."
	}

	return fmt.Sprintf(
		"Request accepted. State: %s. Cancelled executions: %d.",
		result.Availability.State,
		result.CancelledExecutions,
	)
}

func (s *DesktopService) PauseWorker() string {
	return s.requestManagement(ipc.MethodPauseWorker, nil)
}

func (s *DesktopService) ResumeWorker() string {
	return s.requestManagement(ipc.MethodResumeWorker, nil)
}

func (s *DesktopService) SetGamingMode(enabled bool) string {
	return s.requestManagement(
		ipc.MethodSetGamingMode,
		ipc.GamingModeRequest{Enabled: enabled},
	)
}

func (s *DesktopService) CancelActiveJobs() string {
	return s.requestManagement(ipc.MethodCancelActiveJobs, nil)
}

func (s *DesktopService) workerExitConfirmed() bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}

	worker := filepath.Join(
		filepath.Dir(exe),
		"InferionWorker.exe",
	)

	identity, err := lifecycle.InstallationIdentity(worker)
	if err != nil {
		return false
	}

	release, err := lifecycle.AcquireInstallationGuard(identity)
	if err != nil {
		return false
	}

	defer release()

	s.launchMu.Lock()
	launching := s.launchAttempted
	s.launchMu.Unlock()

	if launching {
		return false
	}

	running, err := existingWorker(s.master)

	return err == nil && !running
}

func (s *DesktopService) stopWorker() (string, bool) {
	intent, err := lifecycle.UserIntentStore(
		s.master,
		s.channel,
	)

	if err != nil {
		return "Unable to locate lifecycle state.", false
	}

	if err := intent.SetStopped(true); err != nil {
		return fmt.Sprintf(
			"Unable to persist Stop intent: %v",
			err,
		), false
	}

	deadline := time.Now().Add(45 * time.Second)

	accepted := false

	for time.Now().Before(deadline) {

		if s.workerExitConfirmed() {
			return "Worker and installer guards released. Automatic startup disabled until explicit Start.", true
		}

		if !accepted {
			ctx, cancel := context.WithDeadline(
				context.Background(),
				time.Now().Add(min(time.Until(deadline), 4*time.Second)),
			)

			result, callErr := s.managementCall(
				ctx, ipc.MethodStopWorker, nil,
			)

			cancel()

			accepted = callErr == nil && result.Accepted
		}

		time.Sleep(500 * time.Millisecond)
	}

	return "Stop intent saved. Shutdown is still pending; termination has not been confirmed.", false
}

func (s *DesktopService) StopWorker() string {
	s.operationMu.Lock()
	defer s.operationMu.Unlock()

	message, _ := s.stopWorker()
	return message
}

func (s *DesktopService) RestartWorker() string {
	s.operationMu.Lock()
	defer s.operationMu.Unlock()

	message, confirmed := s.stopWorker()

	if !confirmed {
		return "Restart deferred. " + message
	}

	s.mu.Lock()
	s.state.IPCConnected = false
	s.state.Snapshot = nil
	s.mu.Unlock()

	return s.startWorker("", true)
}

func (s *DesktopService) ExitDesktop() {
	if s.quit != nil {
		s.quit()
	}
}

func (s *DesktopService) ExitAll() string {
	s.operationMu.Lock()
	defer s.operationMu.Unlock()

	message, confirmed := s.stopWorker()

	if confirmed && s.quit != nil {
		s.quit()
	}

	return message
}

var desktopWindowDLL = windows.NewLazySystemDLL("user32.dll")
var desktopIsIconic = desktopWindowDLL.NewProc("IsIconic")
var desktopShowWindowAsync = desktopWindowDLL.NewProc("ShowWindowAsync")

func nativeWindowMinimized(window *application.WebviewWindow) bool {
	hwnd := uintptr(window.NativeWindow())

	if hwnd == 0 {
		return false
	}

	result, _, _ := desktopIsIconic.Call(hwnd)

	return result != 0
}

func restoreNativeWindow(window *application.WebviewWindow) {
	if !nativeWindowMinimized(window) {
		return
	}

	hwnd := uintptr(window.NativeWindow())

	// SW_RESTORE. No short variable declaration.
	desktopShowWindowAsync.Call(hwnd, 9)
}
