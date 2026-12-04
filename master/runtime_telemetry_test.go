package main

import (
	"ai-cluster/protocol"
	"testing"
	"time"
)

func TestRuntimeTelemetryReady(t *testing.T) {
	setupRuntimeTestCatalog(t)

	compute := validTestCompute()

	now := time.Now().UTC()

	compute.MeasuredAt = now
	compute.CUDAInitialized = true
	compute.CUDADriverAPI = 13050
	compute.RuntimeReady = true
	compute.RuntimeID = authorizedRuntimeID
	compute.RuntimeVersion = "b12674"
	compute.RuntimeMeasuredAt = &now
	compute.CUDADevices[0].ComputeMajor = 12

	node := protocol.Node{
		OS:      "windows",
		Arch:    "amd64",
		Compute: compute,
		Capabilities: &protocol.WorkerCapabilities{
			ComputeReady: true,
		},
	}

	if err := validateComputeTelemetry(&node); err != nil {
		t.Fatal(err)
	}

	if !node.Compute.RuntimeReady {
		t.Fatal("Valid runtime readiness rejected")
	}

	if node.Capabilities.ComputeReady {
		t.Fatal("Inference readiness prematurely enabled")
	}

	expired := now.Add(-11 * time.Minute)

	compute.RuntimeMeasuredAt = &expired

	if err := validateComputeTelemetry(&node); err != nil {
		t.Fatal(err)
	}

	if compute.RuntimeReady ||
		compute.RuntimeID != "" ||
		compute.RuntimeVersion != "" ||
		compute.RuntimeMeasuredAt != nil {
		t.Fatal("Expired runtime readiness accepted")
	}
}
