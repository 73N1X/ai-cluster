package main

import (
	"ai-cluster/protocol"
	"testing"
	"time"
)

func TestNormalizeInferenceEngineTelemetry(t *testing.T) {
	setupRuntimeTestCatalog(t)
	setupModelTestCatalog(t)

	masterModelCatalog.Models[0].ContextTokens = 32768

	model := masterModelCatalog.Models[0]

	const uuid = "GPU-11111111-1111-1111-1111-111111111111"
	const runtimeID = "llama-b12674-cuda12.4-win-amd64"
	const mib = 1024 * 1024

	now := time.Now().UTC()

	newNode := func() *protocol.Node {
		lastUsed := now.Add(-5 * time.Second)

		return &protocol.Node{
			OS:   "windows",
			Arch: "amd64",

			Capabilities: &protocol.WorkerCapabilities{
				RuntimeProvision:   true,
				ModelProvision:     true,
				GPUSelection:       true,
				InferenceExecution: true,
			},

			Compute: &protocol.ComputeTelemetry{
				CUDAInitialized: true,
				CUDADriverAPI:   13040,
				MeasuredAt:      now,

				RuntimeReady:      true,
				RuntimeID:         runtimeID,
				RuntimeVersion:    "b12674",
				RuntimeMeasuredAt: &now,

				CUDADevices: []protocol.CUDADevice{
					{
						Index:        0,
						UUID:         uuid,
						Name:         "Test GPU",
						ComputeMajor: 8,
						ComputeMinor: 9,
						MemoryBytes:  8192 * mib,
					},
				},

				Models: []protocol.InstalledModelTelemetry{
					{
						ModelID:         model.ID,
						Revision:        model.Revision,
						CatalogSequence: masterModelCatalog.Sequence,
						Installed:       true,
						Verified:        true,
						FilesVerified:   len(model.Files),
						TotalBytes:      model.DownloadBytes,
						MeasuredAt:      now,
					},
				},

				Engines: []protocol.InferenceEngineTelemetry{
					{
						State:   protocol.InferenceEngineIdle,
						Backend: "CUDA",

						GPUUUID:         uuid,
						RuntimeID:       runtimeID,
						ModelID:         model.ID,
						CatalogSequence: masterModelCatalog.Sequence,

						ContextTokens: 1024,
						PID:           1234,

						ModelBufferBytes:   4168 * mib,
						KVBufferBytes:      56 * mib,
						ComputeBufferBytes: 35 * mib,

						CompletedRequests: 3,
						ReusedRequests:    2,

						CreatedAt:  now.Add(-time.Minute),
						LastUsedAt: &lastUsed,
						UpdatedAt:  now,
					},
				},
			},
		}
	}

	cases := []struct {
		name     string
		modify   func(*protocol.Node)
		expected int
	}{
		{
			"Valid engine",
			func(n *protocol.Node) {},
			1,
		},
		{
			"Unknown GPU",
			func(n *protocol.Node) {
				n.Compute.Engines[0].GPUUUID =
					"GPU-22222222-2222-2222-2222-222222222222"
			},
			0,
		},
		{
			"Unknown runtime",
			func(n *protocol.Node) {
				n.Compute.Engines[0].RuntimeID = "unknown"
			},
			0,
		},
		{
			"Unknown model",
			func(n *protocol.Node) {
				n.Compute.Engines[0].ModelID = "unknown"
			},
			0,
		},
		{
			"Invalid state",
			func(n *protocol.Node) {
				n.Compute.Engines[0].State = "unknown"
			},
			0,
		},
		{
			"Invalid counters",
			func(n *protocol.Node) {
				n.Compute.Engines[0].ReusedRequests = 10
			},
			0,
		},
		{
			"Invalid memory",
			func(n *protocol.Node) {
				n.Compute.Engines[0].ModelBufferBytes = 9000 * mib
			},
			0,
		},
		{
			"Invalid catalog",
			func(n *protocol.Node) {
				n.Compute.Engines[0].CatalogSequence++
			},
			0,
		},
		{
			"Missing PID",
			func(n *protocol.Node) {
				n.Compute.Engines[0].PID = 0
			},
			0,
		},
		{
			"Unverified model",
			func(n *protocol.Node) {
				n.Compute.Models[0].Verified = false
			},
			0,
		},
		{
			"CUDA unavailable",
			func(n *protocol.Node) {
				n.Compute.CUDAInitialized = false
			},
			0,
		},
		{
			"Legacy worker",
			func(n *protocol.Node) {
				n.Capabilities.GPUSelection = false
			},
			0,
		},
		{
			"Expired engine",
			func(n *protocol.Node) {
				n.Compute.Engines[0].CreatedAt =
					now.Add(-time.Hour)
			},
			0,
		},
		{
			"Duplicate GPU engine",
			func(n *protocol.Node) {
				n.Compute.Engines = append(
					n.Compute.Engines,
					n.Compute.Engines[0],
				)
			},
			1,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			node := newNode()

			tc.modify(node)

			if err := validateComputeTelemetry(node); err != nil {
				t.Fatal("Heartbeat rejected:", err)
			}

			if len(node.Compute.Engines) != tc.expected {
				t.Fatalf(
					"Accepted engines=%d, expected=%d",
					len(node.Compute.Engines),
					tc.expected,
				)
			}
		})
	}
}
