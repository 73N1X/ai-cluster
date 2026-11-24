package main

import (
	"ai-cluster/protocol"
	"sync"
	"testing"
	"time"
)

func TestHardwareSnapshotIsolation(t *testing.T) {
	cache := &hardwareCache{
		gpus: []protocol.GPU{
			{Name: "Original GPU"},
		},

		gpuMeasuredAt: time.Now(),

		compute: &protocol.ComputeTelemetry{
			MeasuredAt:      time.Now(),
			CUDAInitialized: true,
			CUDADevices: []protocol.CUDADevice{
				{Name: "Original CUDA device"},
			},
		},

		diskFree:  100,
		diskTotal: 200,
	}

	gpus, compute := cache.snapshot()

	gpus[0].Name = "Modified"
	compute.CUDADevices[0].Name = "Modified"

	gpus, compute = cache.snapshot()

	if gpus[0].Name != "Original GPU" {
		t.Fatal("GPU snapshot shares mutable memory")
	}

	if compute.CUDADevices[0].Name != "Original CUDA device" {
		t.Fatal("CUDA snapshot shares mutable memory")
	}

	if compute.DiskFreeBytes != 100 ||
		compute.DiskTotalBytes != 200 {
		t.Fatal("Disk snapshot incorrect")
	}
}

func TestHardwareSnapshotExpiration(t *testing.T) {
	cache := &hardwareCache{
		gpus: []protocol.GPU{
			{Name: "Expired GPU"},
		},

		gpuMeasuredAt: time.Now().Add(-2 * time.Minute),

		compute: &protocol.ComputeTelemetry{
			MeasuredAt:      time.Now().Add(-11 * time.Minute),
			CUDAInitialized: true,
			RuntimeReady:    true,
		},
	}

	gpus, compute := cache.snapshot()

	if len(gpus) != 0 {
		t.Fatal("Expired GPU data returned")
	}

	if compute.CUDAInitialized || compute.RuntimeReady {
		t.Fatal("Expired CUDA capability returned")
	}
}

func TestHardwareCacheConcurrent(t *testing.T) {
	cache := &hardwareCache{}

	var wg sync.WaitGroup

	for i := 0; i < 100; i++ {
		wg.Add(2)

		go func() {
			defer wg.Done()

			cache.mu.Lock()
			cache.gpus = []protocol.GPU{
				{Name: "Test GPU"},
			}
			cache.gpuMeasuredAt = time.Now()
			cache.compute = &protocol.ComputeTelemetry{
				MeasuredAt: time.Now(),
			}
			cache.mu.Unlock()
		}()

		go func() {
			defer wg.Done()
			cache.snapshot()
		}()
	}

	wg.Wait()
}
