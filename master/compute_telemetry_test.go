package main

import (
	"ai-cluster/protocol"
	"testing"
	"time"
)

func validTestCompute() *protocol.ComputeTelemetry {
	return &protocol.ComputeTelemetry{
		CUDAInitialized: true,
		CUDADriverAPI:   12080,
		DiskFreeBytes:   100,
		DiskTotalBytes:  200,
		MeasuredAt:      time.Now().UTC(),

		CUDADevices: []protocol.CUDADevice{
			{
				Index:        0,
				UUID:         "GPU-12345678-1234-1234-1234-123456789abc",
				Name:         "RTX 5070 Ti",
				ComputeMajor: 12,
				ComputeMinor: 0,
				MemoryBytes:  16 * 1024 * 1024 * 1024,
			},
		},
	}
}

func TestComputeTelemetryValid(t *testing.T) {
	node := protocol.Node{
		Compute: validTestCompute(),
		Capabilities: &protocol.WorkerCapabilities{
			ComputeReady: true,
		},
	}

	node.Compute.RuntimeReady = true

	if err := validateComputeTelemetry(&node); err != nil {
		t.Fatal(err)
	}

	if node.Compute.RuntimeReady ||
		node.Capabilities.ComputeReady {
		t.Fatal("Unverified compute readiness accepted")
	}
}

func TestComputeTelemetryInvalid(t *testing.T) {
	cases := map[string]func(*protocol.ComputeTelemetry){
		"invalid disk": func(c *protocol.ComputeTelemetry) {
			c.DiskFreeBytes = 300
		},

		"invalid UUID": func(c *protocol.ComputeTelemetry) {
			c.CUDADevices[0].UUID = "invalid"
		},

		"invalid timestamp": func(c *protocol.ComputeTelemetry) {
			c.MeasuredAt = time.Time{}
		},

		"duplicate device": func(c *protocol.ComputeTelemetry) {
			c.CUDADevices = append(
				c.CUDADevices,
				c.CUDADevices[0],
			)
		},

		"missing devices": func(c *protocol.ComputeTelemetry) {
			c.CUDADevices = nil
		},
	}

	for name, modify := range cases {
		t.Run(name, func(t *testing.T) {
			compute := validTestCompute()

			modify(compute)

			node := protocol.Node{
				Compute: compute,
			}

			if validateComputeTelemetry(&node) == nil {
				t.Fatal("Invalid telemetry accepted")
			}
		})
	}
}

func TestComputeTelemetryLegacy(t *testing.T) {
	node := protocol.Node{}

	if err := validateComputeTelemetry(&node); err != nil {
		t.Fatal(err)
	}
}
