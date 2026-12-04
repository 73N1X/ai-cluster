//go:build windows

package main

import (
	"context"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

var adaptiveUser32 = windows.NewLazySystemDLL("user32.dll")

var adaptiveForegroundWindow = adaptiveUser32.NewProc("GetForegroundWindow")

var adaptiveDesktopWindow = adaptiveUser32.NewProc("GetDesktopWindow")

var adaptiveShellWindow = adaptiveUser32.NewProc("GetShellWindow")

var adaptiveWindowRect = adaptiveUser32.NewProc("GetWindowRect")

var adaptiveMonitorFromWindow = adaptiveUser32.NewProc("MonitorFromWindow")

var adaptiveMonitorInfo = adaptiveUser32.NewProc("GetMonitorInfoW")

var adaptiveWindowPID = adaptiveUser32.NewProc("GetWindowThreadProcessId")

var adaptiveWindowStyle = adaptiveUser32.NewProc("GetWindowLongW")

var adaptiveWindowVisible = adaptiveUser32.NewProc("IsWindowVisible")

var adaptiveWindowMinimized = adaptiveUser32.NewProc("IsIconic")

type adaptiveRect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

type adaptiveMonitor struct {
	Size    uint32
	Monitor adaptiveRect
	Work    adaptiveRect
	Flags   uint32
}

func adaptiveRectMatches(
	a adaptiveRect,
	b adaptiveRect,
) bool {

	if a.Right <= a.Left ||
		a.Bottom <= a.Top {

		return false
	}

	close := func(x, y int32) bool {

		delta := int64(x) - int64(y)

		return delta >= -2 && delta <= 2
	}

	return close(a.Left, b.Left) &&
		close(a.Top, b.Top) &&
		close(a.Right, b.Right) &&
		close(a.Bottom, b.Bottom)
}

// This detects fullscreen foreground activity,
// not the identity or category of a game.
//
// No executable names or window titles are
// collected, logged or sent to the Master.
func sampleForegroundActivity() policySignal {

	hwnd, _, _ := adaptiveForegroundWindow.Call()

	if hwnd == 0 {
		return policyUnknown
	}

	desktop, _, _ := adaptiveDesktopWindow.Call()
	shell, _, _ := adaptiveShellWindow.Call()

	if hwnd == desktop || hwnd == shell {
		return policyClear
	}

	visible, _, _ := adaptiveWindowVisible.Call(hwnd)
	minimized, _, _ := adaptiveWindowMinimized.Call(hwnd)

	if visible == 0 || minimized != 0 {
		return policyClear
	}

	var pid uint32

	thread, _, _ := adaptiveWindowPID.Call(
		hwnd,
		uintptr(unsafe.Pointer(&pid)),
	)

	if thread == 0 || pid == 0 {
		return policyUnknown
	}

	if pid == uint32(os.Getpid()) {
		return policyClear
	}

	// GWL_STYLE = -16.
	//
	// A regular decorated, maximized window is
	// not treated as fullscreen activity.
	style, _, _ := adaptiveWindowStyle.Call(
		hwnd,
		^uintptr(15),
	)

	const wsCaption = 0x00C00000

	if style&wsCaption == wsCaption {
		return policyClear
	}

	var rect adaptiveRect

	ok, _, _ := adaptiveWindowRect.Call(
		hwnd,
		uintptr(unsafe.Pointer(&rect)),
	)

	if ok == 0 {
		return policyUnknown
	}

	// MONITOR_DEFAULTTONULL = 0.
	monitor, _, _ := adaptiveMonitorFromWindow.Call(
		hwnd,
		0,
	)

	if monitor == 0 {
		return policyUnknown
	}

	info := adaptiveMonitor{}

	info.Size = uint32(unsafe.Sizeof(info))

	ok, _, _ = adaptiveMonitorInfo.Call(
		monitor,
		uintptr(unsafe.Pointer(&info)),
	)

	if ok == 0 {
		return policyUnknown
	}

	if adaptiveRectMatches(
		rect,
		info.Monitor,
	) {

		return policyActive
	}

	return policyClear
}

func startAdaptiveResourcePolicy(
	ctx context.Context,
	cache *hardwareCache,
) {

	go runGPUActivitySampler(ctx, cache)

	go runAdaptiveResourcePolicy(
		ctx,
		cache,
		workerAvailability,
	)
}
