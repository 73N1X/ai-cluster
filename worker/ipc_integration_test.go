package main

import (
	"ai-cluster/ipc"
	"ai-cluster/protocol"
	"context"
	"testing"
	"time"
)

func TestDesktopIPCHeartbeatFreshness(t *testing.T) {
	h := &desktopHeartbeat{}
	if ok, latency, _ := h.snapshot(time.Now()); ok || latency != -1 {
		t.Fatal("unmeasured heartbeat appeared online")
	}
	h.record(true, 17*time.Millisecond)
	if ok, latency, at := h.snapshot(time.Now()); !ok || latency != 17 || at == "" {
		t.Fatal("valid heartbeat missing")
	}
	if ok, latency, _ := h.snapshot(time.Now().Add(21 * time.Second)); ok || latency != -1 {
		t.Fatal("stale heartbeat appeared online")
	}
	h.record(false, time.Second)
	if ok, latency, _ := h.snapshot(time.Now()); ok || latency != -1 {
		t.Fatal("failed heartbeat appeared online")
	}
}
func TestDesktopIPCHardwareDTO(t *testing.T) {
	gpus := []protocol.GPU{{Name: "Fixture", Vendor: "AMD", Backend: "Vulkan", VRAMTotalMB: 8192, VRAMFreeMB: 4096}}
	c := &protocol.ComputeTelemetry{RuntimeReady: true, DiskTotalBytes: 4 * 1048576, DiskFreeBytes: 2 * 1048576, Models: []protocol.InstalledModelTelemetry{{ModelID: "fixture-model", Installed: true, Verified: true, TotalBytes: 1024}}, Engines: []protocol.InferenceEngineTelemetry{{State: protocol.InferenceEngineBusy, ModelID: "fixture-model", Backend: "Vulkan", ContextTokens: 4096}}}
	snap := desktopHardwareSnapshot(gpus, c)
	if len(snap.GPUs) != 1 || snap.GPUs[0].VRAMFreeMB != 4096 || snap.Compute == nil || !snap.Compute.RuntimeReady || len(snap.Compute.Models) != 1 || !snap.Compute.Models[0].Verified || len(snap.Compute.Engines) != 1 || snap.Compute.Engines[0].State != "busy" {
		t.Fatalf("bad hardware snapshot: %+v", snap)
	}
	if snap.Compute.DiskTotalMB == nil || *snap.Compute.DiskTotalMB != 4 || snap.Compute.CPULoadPct != nil || snap.Compute.RAMTotalMB != nil {
		t.Fatal("incorrect disk or invented system telemetry")
	}
	snap.GPUs[0].Name = "mutated"
	if gpus[0].Name != "Fixture" {
		t.Fatal("source GPU mutated")
	}
}
func TestDesktopIPCWorkerIdentity(t *testing.T) {
	h := &ipcWorkerHandler{master: "https://fixture.invalid/dev", channel: "dev"}
	raw, err := h.Handle(context.Background(), ipc.MethodGetWorkerVersion, nil)
	if err != nil {
		t.Fatal(err)
	}
	v, ok := raw.(*ipc.WorkerVersion)
	if !ok || v.Version != Version || v.ReleaseSequence != releaseSequence || v.Channel != "dev" {
		t.Fatal("incorrect worker identity")
	}
	// Stop is now a recognized management operation.
	// Without a lifecycle controller it must fail safely.
	if !ipc.ValidateMethod(ipc.MethodStopWorker) {
		t.Fatal("authorized stop method not recognized")
	}

	if _, err := h.Handle(
		context.Background(),
		ipc.MethodStopWorker,
		nil,
	); err == nil || err.Code != ipc.ErrCodeInternal {
		t.Fatal("stop accepted without lifecycle controller")
	}

	// Arbitrary execution and process control remain forbidden.
	for _, method := range []string{
		"ipc.executeCommand",
		"ipc.runShell",
		"ipc.killProcess",
		"ipc.restartProcess",
		"ipc.unknown",
	} {
		if ipc.ValidateMethod(method) {
			t.Fatalf("unauthorized method recognized: %s", method)
		}

		if _, err := h.Handle(
			context.Background(),
			method,
			nil,
		); err == nil || err.Code != ipc.ErrCodeMethodNotFound {
			t.Fatalf("unauthorized method accepted: %s", method)
		}
	}
}
