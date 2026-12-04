//go:build windows

package main

import (
	"ai-cluster/desktopupdate"
	"ai-cluster/lifecycle"
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var splashUser = windows.NewLazySystemDLL("user32.dll")
var splashGDI = windows.NewLazySystemDLL("gdi32.dll")
var splashKernel = windows.NewLazySystemDLL("kernel32.dll")

var (
	spRegister   = splashUser.NewProc("RegisterClassExW")
	spCreate     = splashUser.NewProc("CreateWindowExW")
	spDefault    = splashUser.NewProc("DefWindowProcW")
	spShow       = splashUser.NewProc("ShowWindow")
	spDestroy    = splashUser.NewProc("DestroyWindow")
	spPeek       = splashUser.NewProc("PeekMessageW")
	spTranslate  = splashUser.NewProc("TranslateMessage")
	spDispatch   = splashUser.NewProc("DispatchMessageW")
	spInvalidate = splashUser.NewProc("InvalidateRect")
	spMetrics    = splashUser.NewProc("GetSystemMetrics")
	spBeginPaint = splashUser.NewProc("BeginPaint")
	spEndPaint   = splashUser.NewProc("EndPaint")
	spFill       = splashUser.NewProc("FillRect")
	spDrawText   = splashUser.NewProc("DrawTextW")

	spBrush     = splashGDI.NewProc("CreateSolidBrush")
	spDelete    = splashGDI.NewProc("DeleteObject")
	spSelect    = splashGDI.NewProc("SelectObject")
	spStock     = splashGDI.NewProc("GetStockObject")
	spTextColor = splashGDI.NewProc("SetTextColor")
	spBkMode    = splashGDI.NewProc("SetBkMode")
	spFont      = splashGDI.NewProc("CreateFontW")

	spModule = splashKernel.NewProc("GetModuleHandleW")
)

type splashRect struct {
	Left, Top, Right, Bottom int32
}

type splashPoint struct {
	X, Y int32
}

type splashMessage struct {
	HWND    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Point   splashPoint
	Private uint32
}

type splashPaint struct {
	DC        uintptr
	Erase     int32
	Rect      splashRect
	Restore   int32
	IncUpdate int32
	Reserved  [32]byte
}

type splashClass struct {
	Size        uint32
	Style       uint32
	Proc        uintptr
	ClassExtra  int32
	WindowExtra int32
	Instance    uintptr
	Icon        uintptr
	Cursor      uintptr
	Background  uintptr
	Menu        *uint16
	Name        *uint16
	SmallIcon   uintptr
}

type splashState struct {
	Title    string
	Detail   string
	Received int64
	Total    int64
}

type nativeUpdateSplash struct {
	mu    sync.RWMutex
	state splashState

	stop chan struct{}
	done chan struct{}
	once sync.Once

	cancel context.CancelFunc
}

// Accessed only on the native window thread.
var activeNativeSplash *nativeUpdateSplash

func splashRGB(r, g, b uint32) uintptr {
	return uintptr(r | g<<8 | b<<16)
}

func splashUTF(value string) *uint16 {
	text, _ := windows.UTF16PtrFromString(value)
	return text
}

func newNativeUpdateSplash(
	cancel context.CancelFunc,
) *nativeUpdateSplash {

	s := &nativeUpdateSplash{
		stop:   make(chan struct{}),
		done:   make(chan struct{}),
		cancel: cancel,
		state: splashState{
			Title:  "Starting Inferion...",
			Detail: "Stable release",
		},
	}

	go s.run()

	return s
}

func (s *nativeUpdateSplash) update(
	title, detail string,
	received, total int64,
) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.state = splashState{
		Title:    title,
		Detail:   detail,
		Received: received,
		Total:    total,
	}
}

func (s *nativeUpdateSplash) snapshot() splashState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.state
}

func (s *nativeUpdateSplash) close() {
	s.once.Do(func() {
		close(s.stop)
	})

	select {
	case <-s.done:
	case <-time.After(2 * time.Second):
	}
}

func splashFill(
	dc uintptr,
	left, top, right, bottom int32,
	color uintptr,
) {
	brush, _, _ := spBrush.Call(color)

	if brush == 0 {
		return
	}

	defer spDelete.Call(brush)

	rect := splashRect{left, top, right, bottom}

	spFill.Call(
		dc,
		uintptr(unsafe.Pointer(&rect)),
		brush,
	)
}

func splashText(
	dc uintptr,
	value string,
	top, bottom int32,
	size int,
	bold bool,
	color uintptr,
) {
	face := splashUTF("Segoe UI")

	weight := uintptr(400)
	if bold {
		weight = 600
	}

	font, _, _ := spFont.Call(
		uintptr(int64(-size)),
		0, 0, 0, weight,
		0, 0, 0, 1, 0, 0, 5, 0,
		uintptr(unsafe.Pointer(face)),
	)

	if font != 0 {
		old, _, _ := spSelect.Call(dc, font)
		defer spDelete.Call(font)
		defer spSelect.Call(dc, old)
	} else {
		stock, _, _ := spStock.Call(17)
		old, _, _ := spSelect.Call(dc, stock)
		defer spSelect.Call(dc, old)
	}

	spBkMode.Call(dc, 1)
	spTextColor.Call(dc, color)

	rect := splashRect{24, top, 396, bottom}

	text := splashUTF(value)

	// DT_CENTER | DT_VCENTER | DT_SINGLELINE |
	// DT_END_ELLIPSIS | DT_NOPREFIX.
	spDrawText.Call(
		dc,
		uintptr(unsafe.Pointer(text)),
		^uintptr(0),
		uintptr(unsafe.Pointer(&rect)),
		0x8825,
	)
}

func splashWindowProc(
	hwnd uintptr,
	message uint32,
	wparam, lparam uintptr,
) uintptr {

	switch message {

	case 0x0014: // WM_ERASEBKGND
		return 1

	case 0x0010: // WM_CLOSE

		if activeNativeSplash != nil &&
			activeNativeSplash.cancel != nil {

			activeNativeSplash.cancel()
		}

		return 0

	case 0x0100: // WM_KEYDOWN

		if wparam == 0x1B &&
			activeNativeSplash != nil &&
			activeNativeSplash.cancel != nil {

			activeNativeSplash.cancel()

			return 0
		}

	case 0x000F: // WM_PAINT

		var paint splashPaint

		dc, _, _ := spBeginPaint.Call(
			hwnd,
			uintptr(unsafe.Pointer(&paint)),
		)

		if dc == 0 {
			return 0
		}

		defer spEndPaint.Call(
			hwnd,
			uintptr(unsafe.Pointer(&paint)),
		)

		background := splashRGB(23, 25, 35)
		accent := splashRGB(129, 140, 248)
		white := splashRGB(245, 246, 250)
		muted := splashRGB(162, 168, 187)

		splashFill(dc, 0, 0, 420, 310, background)

		if !drawInferionSplashBrand(dc) {
			splashText(dc, "INFERION", 108, 144, 28, true, white)
		}

		splashText(
			dc,
			"INDEPENDENT NODES. COLLECTIVE INTELLIGENCE.",
			149, 168, 11, false, muted,
		)

		if activeNativeSplash == nil {
			return 0
		}

		state := activeNativeSplash.snapshot()

		splashText(
			dc, state.Title, 183, 211, 18, true, white,
		)

		splashText(
			dc, state.Detail, 217, 240, 13, false, muted,
		)

		if state.Total > 0 {

			received := max(
				int64(0),
				min(state.Received, state.Total),
			)

			width := int32(
				float64(received) /
					float64(state.Total) * 332,
			)

			splashFill(
				dc, 44, 251, 376, 257,
				splashRGB(54, 58, 75),
			)

			if width > 0 {
				splashFill(
					dc, 44, 251, 44+width, 257, accent,
				)
			}
		}

		footer := "STABLE RELEASE · WINDOWS X64"

		if activeNativeSplash.cancel != nil {
			footer = "Press Esc to continue without waiting"
		}

		splashText(
			dc, footer, 277, 295, 11, false, muted,
		)

		return 0
	}

	result, _, _ := spDefault.Call(
		hwnd, uintptr(message), wparam, lparam,
	)

	return result
}

var splashCallback = syscall.NewCallback(
	splashWindowProc,
)

func (s *nativeUpdateSplash) run() {

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(s.done)

	activeNativeSplash = s
	defer func() {
		activeNativeSplash = nil
	}()

	instance, _, _ := spModule.Call(0)

	className := splashUTF(
		"InferionNativeUpdateSplashR2",
	)

	class := splashClass{
		Size:     uint32(unsafe.Sizeof(splashClass{})),
		Proc:     splashCallback,
		Instance: instance,
		Name:     className,
	}

	registered, _, err := spRegister.Call(
		uintptr(unsafe.Pointer(&class)),
	)

	if registered == 0 &&
		!errors.Is(err, windows.ERROR_CLASS_ALREADY_EXISTS) {

		return
	}

	screenWidth, _, _ := spMetrics.Call(0)
	screenHeight, _, _ := spMetrics.Call(1)

	x := max(0, (int(screenWidth)-420)/2)
	y := max(0, (int(screenHeight)-310)/2)

	title := splashUTF("Inferion Update")

	hwnd, _, _ := spCreate.Call(
		0x00040000,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(title)),
		0x80800000,
		uintptr(x), uintptr(y), 420, 310,
		0, 0, instance, 0,
	)

	if hwnd == 0 {
		return
	}

	defer spDestroy.Call(hwnd)

	spShow.Call(hwnd, 5)

	ticker := time.NewTicker(
		50 * time.Millisecond,
	)
	defer ticker.Stop()

	last := splashState{}

	for {

		select {
		case <-s.stop:
			return
		case <-ticker.C:
		}

		next := s.snapshot()

		if next != last {
			spInvalidate.Call(hwnd, 0, 0)
			last = next
		}

		var msg splashMessage

		for {

			available, _, _ := spPeek.Call(
				uintptr(unsafe.Pointer(&msg)),
				0, 0, 0, 1,
			)

			if available == 0 {
				break
			}

			if msg.Message == 0x0012 {
				return
			}

			spTranslate.Call(
				uintptr(unsafe.Pointer(&msg)),
			)

			spDispatch.Call(
				uintptr(unsafe.Pointer(&msg)),
			)
		}
	}
}

// Existing installation guard remains authoritative.
// When another updater owns it, display a startup window
// rather than silently exiting.
func waitDesktopStartupGuard() (func(), error) {

	release, err := acquireDesktopStartupGuard()

	if !errors.Is(err, lifecycle.ErrInstallationBusy) {
		return release, err
	}

	splash := newNativeUpdateSplash(nil)
	defer splash.close()

	splash.update(
		"Finishing update...",
		"Waiting for the Desktop installer",
		0, 0,
	)

	deadline := time.Now().Add(
		150 * time.Second,
	)

	for time.Now().Before(deadline) {

		time.Sleep(300 * time.Millisecond)

		release, err = acquireDesktopStartupGuard()

		if !errors.Is(err, lifecycle.ErrInstallationBusy) {
			return release, err
		}
	}

	return nil, err
}

// Startup check runs before the main WebView application
// and only for the managed Stable Desktop installation.
func desktopStartupUpdate() bool {

	if !isManagedDesktop() ||
		desktopReadyPath != "" {

		return false
	}

	// Install an already verified pending update first.
	if maybeInstallDesktopOnStartup() {
		return true
	}

	installed, err := desktopInstalledSequence()

	if err != nil {
		return false
	}

	key, err := stableSigningKey()

	if err != nil {
		return false
	}

	root, err := desktopStagingDirectory()

	if err != nil {
		return false
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		2*time.Minute,
	)
	defer cancel()

	splash := newNativeUpdateSplash(cancel)
	defer splash.close()

	splash.update(
		"Checking for updates...",
		"Connecting to Stable release service",
		0, 0,
	)

	started := time.Now()

	pending, err := desktopupdate.Stage(
		ctx,
		root,
		installed,
		key,
		func(received, total int64) {

			elapsed := time.Since(started).Seconds()

			if elapsed < 0.01 {
				elapsed = 0.01
			}

			speed := float64(received) /
				elapsed / 1048576

			detail := fmt.Sprintf(
				"%.2f / %.2f MiB · %.2f MiB/s",
				float64(received)/1048576,
				float64(total)/1048576,
				speed,
			)

			if received == total && total > 0 {

				splash.update(
					"Verifying update...",
					"Checking downloaded executable",
					received, total,
				)

				return
			}

			splash.update(
				"Downloading update...",
				detail,
				received, total,
			)
		},
	)

	if err != nil || ctx.Err() != nil {

		// Offline, cancelled or timed out:
		// keep the installed Desktop executable.
		return false
	}

	if pending == nil {
		return false
	}

	splash.update(
		"Update verified",
		"Preparing Desktop installation",
		pending.Manifest.Size,
		pending.Manifest.Size,
	)

	return maybeInstallDesktopOnStartup()
}
