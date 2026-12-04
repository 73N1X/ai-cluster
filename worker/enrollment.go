package main

import (
	"ai-cluster/lifecycle"
	"ai-cluster/protocol"
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

var client = &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func validSecret(s string) bool { _, err := hex.DecodeString(s); return len(s) == 64 && err == nil }
func post(ctx context.Context, master, token, endpoint string, node any, expected int, out any) (int, error) {
	data, err := json.Marshal(node)
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, master+endpoint, bytes.NewReader(data))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != expected {
		return resp.StatusCode, fmt.Errorf("master returned HTTP %d", resp.StatusCode)
	}
	if out != nil {
		err = json.NewDecoder(io.LimitReader(resp.Body, protocol.MaxInferenceJobJSONBytes)).Decode(out)
	} else {
		_, err = io.Copy(io.Discard, io.LimitReader(resp.Body, 65536))
	}
	return resp.StatusCode, err
}

var defaultMaster = "https://clusternode.prestapp.xyz"

func main() {
	if handleComputeProbeMode() {
		return
	}

	if handleUpdateMode() {
		return
	}

	masterFlag := flag.String("master", defaultMaster, "Master origin")
	invite := flag.Bool("invite", false, "Prompt for a one-time invitation")
	local := flag.Bool("allow-local-http", false, "Allow HTTP only on loopback for testing")
	flag.BoolVar(
		&benchmarkEnabled,
		"benchmark",
		false,
		"Run one private TCP benchmark per available Worker",
	)

	disableDesktopIPC := flag.Bool("no-desktop-ipc", false, "Disable local Desktop IPC")
	allowRemoteManagement := flag.Bool("allow-remote-management", false, "Opt in to remote diagnostics and signed update checks")
	flag.Parse()
	u, err := url.Parse(*masterFlag)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/" && u.Path != "/dev" && u.Path != "/dev/") {
		log.Fatal("Invalid master origin")
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && *local && (u.Hostname() == "127.0.0.1" || u.Hostname() == "::1")) {
		log.Fatal("HTTPS required")
	}
	master := strings.TrimRight(u.String(), "/")

	releaseInstance, err := acquireWorkerInstance(master)
	if err != nil {
		log.Fatal(err)
	}
	defer releaseInstance()

	dir, err := os.UserConfigDir()
	if err != nil {
		log.Fatal(err)
	}
	dir = filepath.Join(dir, "InferionStable")

	runIntent, err := lifecycle.NewIntentStore(
		dir,
		master,
		updateChannel,
	)

	if err != nil {
		log.Fatalf(
			"Lifecycle initialization failed: %v",
			err,
		)
	}
	allowed, intentErr := runIntent.MayStart()

	if intentErr != nil {
		log.Fatalf(
			"Cannot read Worker lifecycle intent: %v",
			intentErr,
		)
	}

	if !allowed {
		log.Print(
			"Worker startup suppressed by local Stop intent",
		)
		return
	}

	id := nodeID()
	sum := sha256.Sum256([]byte(master + "\n" + id))
	path := filepath.Join(dir, fmt.Sprintf("credential-%x.bin", sum))
	hostname, err := os.Hostname()
	if err != nil {
		log.Fatal(err)
	}
	node := protocol.Node{ID: id, Hostname: hostname, OS: runtime.GOOS, Arch: runtime.GOARCH, Version: Version}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	token, err := loadCredential(path)
	if err != nil && !os.IsNotExist(err) {
		log.Fatalf("Credential read failed: %v", err)
	}
	if token == "" {

		fmt.Print("Invitation (input visible): ")
		code, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		code = strings.TrimSpace(code)
		if !validSecret(code) {
			log.Fatal("Invalid invitation format")
		}
		node.GPUs = detectGPUs()
		populateWorkerAvailability(&node)
		var reply struct {
			Token string `json:"worker_token"`
			ID    string `json:"node_id"`
		}
		_, err := post(ctx, master, code, "/api/v1/nodes/enroll", node, 201, &reply)
		if err != nil {
			log.Fatal(err)
		}
		if !validSecret(reply.Token) || reply.ID != id {
			log.Fatal("Invalid enrollment response")
		}
		if err := saveCredential(path, reply.Token); err != nil {
			log.Fatalf("Enrollment succeeded but credential save failed; administrator recovery required: %v", err)
		}
		token = reply.Token
		log.Print("Enrollment successful; credential saved")
	} else if *invite {
		log.Print("Existing credential retained; invitation not requested")
	}

	initializeInferenceManagers(ctx)

	workerAvailability.enableResourceDrain()

	drainMonitorDone := make(chan struct{})

	go func() {
		defer close(drainMonitorDone)
		runAvailabilityDrainMonitor(ctx)
	}()

	go runInferencePressureMonitor(ctx)

	defer func() {
		stop()

		<-drainMonitorDone

		if err := shutdownInferenceManagers(); err != nil {
			log.Printf("Inference shutdown cleanup: %v", err)
		}
	}()

	startPersistentInferenceUsage(ctx, dir, master)

	stopInferenceHistory :=
		startPersistentInferenceHistory(ctx, dir, master)

	defer stopInferenceHistory()
	hardware := startHardwareService(ctx, dir)
	if *allowRemoteManagement {
		go runRemoteManagement(ctx, master, token, id, hardware)
	}
	desktopStatus := &desktopHeartbeat{}

	localStop := &workerStopController{
		availability: workerAvailability,
		stop:         stop,
		persistStop: func() error {
			return runIntent.SetStopped(true)
		},
	}
	if !*disableDesktopIPC {
		closeDesktopIPC := startDesktopIPC(ctx, &ipcWorkerHandler{
			master: master, channel: updateChannel,
			hardware: hardware, heartbeat: desktopStatus,
			availability: workerAvailability,

			stopController: localStop,
		})
		defer closeDesktopIPC()
	}

	initializeWorkerMemoryCatalog(ctx, dir)

	updateWake := make(chan struct{}, 1)

	updateServiceDone := make(chan struct{})

	go func() {
		defer close(updateServiceDone)
		runUpdateService(
			ctx, dir, stop, updateWake,
		)
	}()

	defer func() {
		stop()
		<-updateServiceDone
	}()

	desktopMigrationDone := make(chan struct{})

	go func() {
		defer close(desktopMigrationDone)
		runDesktopLegacyMigration(ctx, master)
	}()

	defer func() {
		stop()
		<-desktopMigrationDone
	}()

	go runWorkerControl(
		ctx, master, token, id, updateWake,
	)

	log.Printf("AI Cluster Worker v%s | %s | %s | %s", Version, id, hostname, master)
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	connected := false
	networkStarted := false
	networkDone := make(chan struct{})

	defer func() {
		stop()
		if networkStarted {
			<-networkDone
		}
	}()

	for {
		if ctx.Err() != nil {
			break
		}
		node.GPUs, node.Compute = hardware.snapshot()
		populateWorkerAvailability(&node)

		node.Capabilities = workerCapabilities()
		node.Network = snapshotNetworkTelemetry()

		var reply protocol.HeartbeatResponse

		heartbeatStarted := time.Now()
		status, err := post(
			ctx, master, token,
			"/api/v1/nodes/heartbeat",
			node, 200, &reply,
		)
		desktopStatus.record(err == nil, time.Since(heartbeatStarted))

		if err == nil {
			offerRemoteJob(reply.Job, node.ID)
		}
		if status == 401 || status == 403 {
			log.Fatal("Credential rejected or revoked; contact administrator")
		}
		if err != nil {
			log.Printf("Connection error: %v", err)
			connected = false
		} else if !connected {
			log.Print("Connected to Master")
			connected = true
		}

		if err == nil && !networkStarted {
			networkStarted = true

			go func(snapshot protocol.Node) {
				defer close(networkDone)

				runNetworkService(
					ctx, master, token, snapshot, dir,
				)
			}(node)
		}

		select {
		case <-ctx.Done():
		case <-ticker.C:
		}
	}
	workerAvailability.SetBlock(availabilityShutdown, true)

	populateWorkerAvailability(&node)
	node.Available = false
	node.Network = &protocol.NetworkTelemetry{
		Connected:      false,
		BenchmarkReady: false,
		UpdatedAt:      time.Now().UTC(),
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, _ = post(shutdown, master, token, "/api/v1/nodes/heartbeat", node, 200, nil)
	log.Print("Worker shutdown: final heartbeat attempted")
}
