//go:build windows

package main

import (
	"ai-cluster/ipc"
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
	Protocol   ipc.ProtocolInfo     `json:"protocol"`
	Version    ipc.WorkerVersion    `json:"version"`
	Status     ipc.WorkerStatus     `json:"status"`
	Connection ipc.ConnectionStatus `json:"connection"`
	Hardware   ipc.HardwareSnapshot `json:"hardware"`
}

type DesktopState struct {
	Master        string    `json:"master"`
	Channel       string    `json:"channel"`
	IPCConnected  bool      `json:"ipc_connected"`
	Error         string    `json:"error,omitempty"`
	Snapshot      *Snapshot `json:"snapshot,omitempty"`
	CheckedAt     string    `json:"checked_at"`
	LaunchMessage string    `json:"launch_message,omitempty"`
}

type DesktopService struct {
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
	s.mu.RLock()
	defer s.mu.RUnlock()
	state := s.state
	state.LaunchMessage = s.launchMessage
	return state
}

func (s *DesktopService) HideWindow() {
	if s.hide != nil {
		s.hide()
	}
}

func (s *DesktopService) read(ctx context.Context) (*Snapshot, error) {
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
	s.mu.Lock()
	s.state = state
	s.mu.Unlock()
	return label
}

func main() {
	master := flag.String("master", "https://clusternode.prestapp.xyz/dev", "Exact enrolled Worker master origin")
	channel := flag.String("channel", "dev", "Worker channel (dev or prod)")
	flag.Parse()
	origin := strings.TrimRight(*master, "/")
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (*channel != "dev" && *channel != "prod") {
		log.Fatal("Invalid Worker master/channel")
	}
	releaseDesktop, guardErr := acquireWorkerInstance(desktopInstanceIdentity)
	if guardErr != nil {
		return
	}
	defer releaseDesktop()
	s := &DesktopService{master: origin, channel: *channel, state: DesktopState{Master: origin, Channel: *channel}}
	content, err := fs.Sub(assets, "frontend/dist")
	if err != nil {
		log.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var quitting atomic.Bool
	app := application.New(application.Options{
		Name: "Inferion Desktop", Description: "Local Worker monitor",
		Services: []application.Service{application.NewService(s)},
		Assets:   application.AssetOptions{Handler: application.AssetFileServerFS(content)},
		Windows:  application.WindowsOptions{DisableQuitOnLastWindowClosed: true},
	})
	app.SetIcon(appIcon)
	window := app.Window.NewWithOptions(application.WebviewWindowOptions{Title: "Inferion Worker", Width: 1240, Height: 820, MinWidth: 850, MinHeight: 600, BackgroundColour: application.NewRGB(248, 249, 251), URL: "/"})
	s.hide = func() { window.Hide() }
	window.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if !quitting.Load() {
			e.Cancel()
			window.Hide()
		}
	})
	tray := app.SystemTray.New()
	tray.SetIcon(trayPending)
	tray.SetLabel("Inferion - Connecting")
	show := func() { window.Show(); window.Focus() }
	menu := app.NewMenu()
	menu.Add("Open Inferion").OnClick(func(_ *application.Context) { show() })
	menu.Add("Hide window").OnClick(func(_ *application.Context) { window.Hide() })
	menu.AddSeparator()
	menu.Add("Exit Desktop (keep Worker running)").OnClick(func(_ *application.Context) { quitting.Store(true); cancel(); app.Quit() })
	tray.SetMenu(menu)
	tray.OnClick(show)
	window.Center()
	window.Show()
	go s.StartWorker()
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
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
