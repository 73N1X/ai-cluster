package main

import (
	"ai-cluster/protocol"
	"sync"
	"testing"
	"time"
)

func TestThroughputSnapshot(t *testing.T) {
	setNetworkConnected("100.76.43.81")
	defer setNetworkDisconnected()

	setBenchmarkReady(true)

	recordThroughput(protocol.ThroughputMeasurement{
		NodeID:     "d0c94b2bef3598bd74ab1288d0f08a98",
		Address:    "100.66.30.95",
		MeasuredAt: time.Now().UTC(),
	})

	snapshot := snapshotNetworkTelemetry()

	if !snapshot.Connected || !snapshot.BenchmarkReady {
		t.Fatal("Network readiness missing")
	}

	if len(snapshot.Throughput) != 1 {
		t.Fatal("Throughput measurement missing")
	}

	setNetworkDisconnected()

	snapshot = snapshotNetworkTelemetry()

	if snapshot.Connected ||
		snapshot.BenchmarkReady ||
		len(snapshot.Throughput) != 0 {
		t.Fatal("Disconnected state retained active telemetry")
	}
}

func TestConcurrentNetworkTelemetry(t *testing.T) {
	setNetworkConnected("100.76.43.81")
	defer setNetworkDisconnected()

	var wg sync.WaitGroup

	for i := 0; i < 20; i++ {
		wg.Add(2)

		go func() {
			defer wg.Done()

			recordThroughput(protocol.ThroughputMeasurement{
				NodeID:     "d0c94b2bef3598bd74ab1288d0f08a98",
				Address:    "100.66.30.95",
				MeasuredAt: time.Now().UTC(),
			})
		}()

		go func() {
			defer wg.Done()
			_ = snapshotNetworkTelemetry()
		}()
	}

	wg.Wait()

	if len(snapshotNetworkTelemetry().Throughput) != 1 {
		t.Fatal("Unexpected throughput state")
	}
}
