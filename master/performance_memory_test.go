package main

import (
	"ai-cluster/protocol"
	"testing"
)

func TestPerformanceDeviceMemoryReady(t *testing.T) {
	const mib uint64 = 1024 * 1024
	const uuid = "GPU-11111111-1111-1111-1111-111111111111"

	model := &protocol.ModelDistribution{
		DownloadBytes: 4 * 1024 * 1024 * 1024,
		ContextTokens: 8192,
	}

	device := protocol.CUDADevice{
		UUID:        uuid,
		MemoryBytes: 8192 * mib,
	}

	gpu := protocol.GPU{
		UUID:        uuid,
		Backend:     "CUDA",
		VRAMTotalMB: 8192,
		VRAMFreeMB:  6000,
	}

	cases := []struct {
		name     string
		modify   func(*protocol.GPU)
		expected bool
	}{
		{"Sufficient VRAM", func(g *protocol.GPU) {}, true},
		{"Insufficient VRAM", func(g *protocol.GPU) {
			g.VRAMFreeMB = 1024
		}, false},
		{"Invalid VRAM", func(g *protocol.GPU) {
			g.VRAMFreeMB = 16384
		}, false},
		{"Different GPU", func(g *protocol.GPU) {
			g.UUID = "GPU-22222222-2222-2222-2222-222222222222"
		}, false},
		{"Unsupported backend", func(g *protocol.GPU) {
			g.Backend = "Vulkan"
		}, false},
		{"Unavailable VRAM", func(g *protocol.GPU) {
			g.VRAMFreeMB = 0
		}, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			candidate := gpu
			tc.modify(&candidate)

			node := &protocol.Node{
				Capabilities: &protocol.WorkerCapabilities{},
				GPUs:         []protocol.GPU{candidate},
			}

			actual := performanceDeviceMemoryReady(
				node, device, model, 1024,
			)

			if actual != tc.expected {
				t.Fatalf(
					"Eligibility=%t, expected=%t",
					actual, tc.expected,
				)
			}
		})
	}
}
