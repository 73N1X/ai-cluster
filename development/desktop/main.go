//go:build windows

package main

import (
	"ai-cluster/ipc"
	"ai-cluster/lifecycle"
	"context"
	"embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

//go:embed frontend/dist
var assets embed.FS

//go:embed assets/app-icon.png
var appIcon []byte

//go:embed assets/tray-offline.png
var trayOffline []byte

//go:embed assets/tray-pending.png
var trayPending []byte

//go:embed assets/tray-ready.png
var trayReady []byte

//go:embed assets/tray-busy.png
var trayBusy []byte

type Snapshot struct {
	Operations          *ipc.OperationsSnapshot `json:"operations,omitempty"`
	Availability        *ipc.AvailabilityStatus `json:"availability,omitempty"`
	ManagementSupported bool                    `json:"management_supported"`
	Protocol            ipc.ProtocolInfo        `json:"protocol"`
	Version             ipc.WorkerVersion       `json:"version"`
	Status              ipc.WorkerStatus        `json:"status"`
	Connection          ipc.ConnectionStatus    `json:"connection"`
	Hardware            ipc.HardwareSnapshot    `json:"hardware"`
}

type DesktopState struct {
	Updates            stableUpdateState  `json:"updates"`
	Preferences        DesktopPreferences `json:"preferences"`
	PreferencesError   string             `json:"preferences_error,omitempty"`
	StopRequested      bool               `json:"stop_requested"`
	IntentError        string             `json:"intent_error,omitempty"`
	Master             string             `json:"master"`
	Channel            string             `json:"channel"`
	IPCConnected       bool               `json:"ipc_connected"`
	Error              string             `json:"error,omitempty"`
	Snapshot           *Snapshot          `json:"snapshot,omitempty"`
	CheckedAt          string             `json:"checked_at"`
	LaunchMessage      string             `json:"launch_message,omitempty"`
	EnrollmentRequired bool               `json:"enrollment_required"`
}

type DesktopService struct {
	preferences     *preferencesStore
	operationMu     sync.Mutex
	ipcMu           sync.Mutex
	quit            func()
	master, channel string
	mu              sync.RWMutex
	state           DesktopState
	hide            func()
	launchMu        sync.Mutex
	launchAttempted bool
	launchMessage   string
}

// Read-only telemetry plus an explicit bundled Worker launch; no credential access.
func (s *DesktopService) GetState() DesktopState {

	acknowledgeDesktopStartup()

	s.mu.RLock()

	state := s.state
	state.Updates = currentStableUpdateState()
	state.LaunchMessage = s.launchMessage

	s.mu.RUnlock()

	state.Preferences, state.PreferencesError =
		s.preferences.snapshot()

	intent, intentErr := lifecycle.UserIntentStore(
		s.master, s.channel,
	)

	if intentErr == nil {
		state.StopRequested, intentErr = intent.Stopped()
	}

	if intentErr != nil {
		state.IntentError = "Local lifecycle state unavailable."
	}
	_, err := enrolledWorker(s.master)
	state.EnrollmentRequired = os.IsNotExist(err)
	return state
}

func (s *DesktopService) HideWindow() {
	if s.hide != nil {
		s.hide()
	}
}

func (s *DesktopService) read(ctx context.Context) (*Snapshot, error) {
	s.ipcMu.Lock()
	defer s.ipcMu.Unlock()

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	key, err := ipc.LoadSessionKey(s.master, s.channel)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("No IPC key yet. Start a compatible enrolled Worker under this Windows account.")
		}
		return nil, fmt.Errorf("Local IPC key unavailable")
	}
	defer clear(key)
	name, err := ipc.PipeName(s.master, s.channel)
	if err != nil {
		return nil, fmt.Errorf("Invalid local endpoint")
	}
	conn, err := ipc.DialPipeContext(ctx, name)
	if err != nil {
		return nil, fmt.Errorf("Worker IPC not reachable")
	}
	defer conn.Close()
	client, err := ipc.NewClient(conn, key)
	clear(key)
	if err != nil {
		return nil, fmt.Errorf("IPC client unavailable")
	}
	defer client.Close()
	var snap Snapshot
	calls := []struct {
		method string
		target any
	}{
		{ipc.MethodGetProtocolInfo, &snap.Protocol},
		{ipc.MethodGetWorkerVersion, &snap.Version},
		{ipc.MethodGetWorkerStatus, &snap.Status},
		{ipc.MethodGetConnectionStatus, &snap.Connection},
		{ipc.MethodGetHardwareSnapshot, &snap.Hardware},
	}
	for _, c := range calls {
		if err := client.Call(ctx, c.method, nil, c.target); err != nil {
			return nil, fmt.Errorf("Authenticated IPC query failed (%s)", c.method)
		}
		if c.method == ipc.MethodGetProtocolInfo && (snap.Protocol.IPCVersion != ipc.ProtocolVersion || snap.Protocol.Master != s.master || snap.Protocol.Channel != s.channel) {
			return nil, fmt.Errorf("Worker identity or IPC version mismatch")
		}
	}
	if snap.Version.Version != snap.Protocol.WorkerVersion || snap.Version.Channel != s.channel {
		return nil, fmt.Errorf("Worker version identity mismatch")
	}
	var availability ipc.AvailabilityStatus

	if err := client.Call(
		ctx,
		ipc.MethodGetAvailability,
		nil,
		&availability,
	); err == nil {
		snap.Availability = &availability
		snap.ManagementSupported = true
	}

	var operations ipc.OperationsSnapshot

	if err := client.Call(
		ctx,
		ipc.MethodGetOperations,
		nil,
		&operations,
	); err == nil {

		snap.Operations = &operations
	}

	return &snap, nil
}

func (s *DesktopService) poll(ctx context.Context) string {
	call, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	snap, err := s.read(call)
	state := DesktopState{Master: s.master, Channel: s.channel, CheckedAt: time.Now().UTC().Format(time.RFC3339Nano)}
	label := "Inferion - Worker unavailable"
	if err != nil {
		state.Error = err.Error()
	} else {
		state.IPCConnected = true
		state.Snapshot = snap
		label = "Inferion - Worker local, Master offline"
		if snap.Connection.HTTPMaster {
			label = "Inferion - Connected"
		}
		if snap.Connection.InferenceReady {
			label = "Inferion - Ready"
		}
		if snap.Hardware.Compute != nil {
			for _, e := range snap.Hardware.Compute.Engines {
				if strings.EqualFold(e.State, "busy") {
					label = "Inferion - Computing"
					break
				}
			}
		}
	}
	if state.Snapshot != nil &&
		state.Snapshot.Availability != nil &&
		!state.Snapshot.Availability.Accepting {

		label = "Inferion - " + state.Snapshot.Availability.State
	}

	s.mu.Lock()
	s.state = state
	s.mu.Unlock()
	return label
}

func main() {

	if handleDesktopInstallMode() {
		return
	}

	initializeDesktopHandoff()

	master := flag.String("master", bundledMaster, "Exact enrolled Worker master origin")
	channel := flag.String("channel", bundledChannel, "Worker release channel")
	flag.Parse()
	origin := strings.TrimRight(*master, "/")
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (origin != bundledMaster || *channel != bundledChannel) {
		log.Fatal("Invalid Worker master/channel")
	}
	releaseStartup, startupErr := waitDesktopStartupGuard()

	if startupErr != nil {
		log.Printf("Desktop startup guard: %v", startupErr)
		return
	}

	releaseDesktop, guardErr := acquireWorkerInstance(desktopInstanceIdentity)

	releaseStartup()
	if guardErr != nil {
		return
	}
	defer releaseDesktop()

	if desktopStartupUpdate() {
		return
	}

	go ensureManagedLauncher()

	s := &DesktopService{preferences: newPreferencesStore(), master: origin, channel: *channel, state: DesktopState{Master: origin, Channel: *channel}}
	content, err := fs.Sub(assets, "frontend/dist")
	if err != nil {
		log.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var quitting atomic.Bool
	app := application.New(application.Options{
		Name: "Inferion Desktop", Description: "Local Worker management",
		Services: []application.Service{application.NewService(s)},
		Assets:   application.AssetOptions{Handler: application.AssetFileServerFS(content)},
		Windows:  application.WindowsOptions{DisableQuitOnLastWindowClosed: true},
	})
	s.quit = func() {
		if quitting.CompareAndSwap(false, true) {
			cancel()
			app.Quit()
		}
	}

	app.SetIcon(appIcon)
	window := app.Window.NewWithOptions(application.WebviewWindowOptions{Title: "Inferion Desktop", Width: 1240, Height: 820, MinWidth: 850, MinHeight: 600, BackgroundColour: application.NewRGB(10, 13, 24), URL: "/"})
	window.OnWindowEvent(
		events.Common.WindowRuntimeReady,
		func(e *application.WindowEvent) {
			applyNativeWindowIcon(window)
		},
	)

	s.hide = func() { window.Hide() }
	window.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if !quitting.Load() {
			e.Cancel()

			prefs, _ := s.preferences.snapshot()

			if prefs.CloseToTray {
				window.Hide()
			} else {
				go s.ExitDesktop()
			}
		}
	})
	tray := app.SystemTray.New()
	tray.SetIcon(trayPending)
	tray.SetLabel("Inferion - Connecting")
	show := func() {
		window.Show()
		restoreNativeWindow(window)
		window.Focus()
	}
	menu := app.NewMenu()
	menu.Add("Open Inferion").OnClick(func(_ *application.Context) { show() })
	menu.Add("Hide window").OnClick(func(_ *application.Context) { window.Hide() })
	menu.AddSeparator()
	runTrayAction := func(action func() string) {
		go func() {
			message := action()
			s.mu.Lock()
			s.launchMessage = message
			s.mu.Unlock()
		}()
	}

	menu.Add("Start Worker").OnClick(func(_ *application.Context) {
		runTrayAction(s.StartWorker)
	})

	menu.Add("Pause Worker").OnClick(func(_ *application.Context) {
		runTrayAction(s.PauseWorker)
	})

	menu.Add("Resume Worker").OnClick(func(_ *application.Context) {
		runTrayAction(s.ResumeWorker)
	})

	menu.Add("Restart Worker").OnClick(func(_ *application.Context) {
		runTrayAction(s.RestartWorker)
	})

	menu.Add("Stop Worker").OnClick(func(_ *application.Context) {
		runTrayAction(s.StopWorker)
	})

	menu.AddSeparator()

	menu.Add("Exit Desktop (keep Worker running)").OnClick(func(_ *application.Context) {
		s.ExitDesktop()
	})

	menu.Add("Exit Desktop and stop Worker").OnClick(func(_ *application.Context) {
		runTrayAction(s.ExitAll)
	})
	tray.SetMenu(menu)
	tray.OnClick(show)
	window.Center()

	prefs, _ := s.preferences.snapshot()

	if prefs.StartInTray {
		window.Hide()
	} else {
		window.Show()
	}

	go s.startWorkerAutomatically()
	// Poll in Go, so hidden WebView timer throttling cannot stop monitoring.
	go func() {
		timer := time.NewTimer(time.Second)
		defer timer.Stop()
		last := ""
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
			}
			currentPrefs, _ := s.preferences.snapshot()

			if currentPrefs.MinimizeToTray &&
				nativeWindowMinimized(window) {
				window.Hide()
			}

			label := s.poll(ctx)
			if ctx.Err() != nil {
				return
			}
			if label != last {
				tray.SetLabel(label)
				switch label {
				case "Inferion - Ready":
					tray.SetIcon(trayReady)
				case "Inferion - Computing":
					tray.SetIcon(trayBusy)
				case "Inferion - Worker unavailable":
					tray.SetIcon(trayOffline)
				default:
					tray.SetIcon(trayPending)
				}
				last = label
			}
			timer.Reset(3 * time.Second)
		}
	}()
	go s.runStableUpdateChecks(ctx)

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
