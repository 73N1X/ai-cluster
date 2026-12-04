package main

import (
	"ai-cluster/protocol"
	"runtime"
	"sort"
	"sync"
	"time"
)

var telemetry struct {
	sync.RWMutex

	connected      bool
	address        string
	benchmarkReady bool
	updatedAt      time.Time

	peers      map[string]protocol.PeerLink
	throughput map[string]protocol.ThroughputMeasurement
}

func setNetworkConnected(address string) {
	telemetry.Lock()
	defer telemetry.Unlock()

	telemetry.connected = true
	telemetry.address = address
	telemetry.benchmarkReady = false
	telemetry.updatedAt = time.Now().UTC()

	telemetry.peers = make(map[string]protocol.PeerLink)
	telemetry.throughput = make(map[string]protocol.ThroughputMeasurement)
}

func setNetworkDisconnected() {
	telemetry.Lock()
	defer telemetry.Unlock()

	telemetry.connected = false
	telemetry.address = ""
	telemetry.benchmarkReady = false
	telemetry.updatedAt = time.Now().UTC()
	telemetry.peers = nil
	telemetry.throughput = nil
}

func setBenchmarkReady(ready bool) {
	telemetry.Lock()
	defer telemetry.Unlock()

	telemetry.benchmarkReady = ready && telemetry.connected
	telemetry.updatedAt = time.Now().UTC()
}

func recordPeerLink(link protocol.PeerLink) {
	telemetry.Lock()
	defer telemetry.Unlock()

	if !telemetry.connected {
		return
	}

	if telemetry.peers == nil {
		telemetry.peers = make(map[string]protocol.PeerLink)
	}

	if len(telemetry.peers) >= 100 {
		if _, exists := telemetry.peers[link.NodeID]; !exists {
			return
		}
	}

	telemetry.peers[link.NodeID] = link
	telemetry.updatedAt = time.Now().UTC()
}

func recordThroughput(result protocol.ThroughputMeasurement) {
	telemetry.Lock()
	defer telemetry.Unlock()

	if !telemetry.connected {
		return
	}

	if telemetry.throughput == nil {
		telemetry.throughput = make(map[string]protocol.ThroughputMeasurement)
	}

	if len(telemetry.throughput) >= 32 {
		if _, exists := telemetry.throughput[result.NodeID]; !exists {
			return
		}
	}

	telemetry.throughput[result.NodeID] = result
	telemetry.updatedAt = time.Now().UTC()
}

func snapshotNetworkTelemetry() *protocol.NetworkTelemetry {
	telemetry.RLock()
	defer telemetry.RUnlock()

	result := &protocol.NetworkTelemetry{
		Connected:      telemetry.connected,
		Address:        telemetry.address,
		BenchmarkReady: telemetry.benchmarkReady,
		UpdatedAt:      telemetry.updatedAt,
	}

	now := time.Now()

	for _, peer := range telemetry.peers {
		if now.Sub(peer.MeasuredAt) > 3*time.Minute {
			continue
		}

		result.Peers = append(result.Peers, peer)
	}

	for _, measurement := range telemetry.throughput {
		if now.Sub(measurement.MeasuredAt) > 24*time.Hour {
			continue
		}

		result.Throughput = append(
			result.Throughput,
			measurement,
		)
	}

	sort.Slice(result.Peers, func(i, j int) bool {
		return result.Peers[i].NodeID < result.Peers[j].NodeID
	})

	sort.Slice(result.Throughput, func(i, j int) bool {
		return result.Throughput[i].NodeID < result.Throughput[j].NodeID
	})

	return result
}

func workerCapabilities() *protocol.WorkerCapabilities {

	memoryState := workerMemoryCatalogState()

	return &protocol.WorkerCapabilities{
		DistributedChat: runtime.GOOS == "windows" &&
			runtime.GOARCH == "amd64" &&
			!benchmarkEnabled &&
			remoteExecutorReady.Load(),

		DistributedWeightedSplit: runtime.GOOS == "windows" &&
			runtime.GOARCH == "amd64" &&
			!benchmarkEnabled &&
			remoteExecutorReady.Load(),

		ModelMemoryProfiles: memoryState.Sequence != 0,
		ModelMemorySequence: memoryState.Sequence,
		ModelMemorySHA256:   memoryState.SHA256,

		DistributedInference: runtime.GOOS == "windows" &&
			runtime.GOARCH == "amd64" &&
			!benchmarkEnabled &&
			remoteExecutorReady.Load(),

		LocalModelSharding: runtime.GOOS == "windows" &&
			runtime.GOARCH == "amd64" &&
			!benchmarkEnabled &&
			remoteExecutorReady.Load(),

		MultiGPUExecution: runtime.GOOS == "windows" &&
			runtime.GOARCH == "amd64" &&
			!benchmarkEnabled &&
			remoteExecutorReady.Load(),

		NativeVulkanProbe: runtime.GOOS == "windows" &&
			runtime.GOARCH == "amd64",

		MultiRuntimeRegistry: runtime.GOOS == "windows" &&
			runtime.GOARCH == "amd64" &&
			!benchmarkEnabled &&
			remoteExecutorReady.Load(),

		MultiBackendPerformance: runtime.GOOS == "windows" &&
			runtime.GOARCH == "amd64" &&
			!benchmarkEnabled &&
			remoteExecutorReady.Load(),

		ProgressivePerformance: runtime.GOOS == "windows" &&
			runtime.GOARCH == "amd64" &&
			!benchmarkEnabled &&
			remoteExecutorReady.Load(),

		BenchmarkCancellation: runtime.GOOS == "windows" &&
			runtime.GOARCH == "amd64" &&
			!benchmarkEnabled &&
			remoteExecutorReady.Load(),

		MultiBackendInference: runtime.GOOS == "windows" &&
			runtime.GOARCH == "amd64" &&
			!benchmarkEnabled &&
			remoteExecutorReady.Load(),

		GPUSelection: runtime.GOOS == "windows" &&
			runtime.GOARCH == "amd64" &&
			!benchmarkEnabled &&
			remoteExecutorReady.Load(),

		ModelProvision: runtime.GOOS == "windows" &&
			runtime.GOARCH == "amd64" &&
			!benchmarkEnabled &&
			remoteExecutorReady.Load(),
		ExtendedToolInput: runtime.GOOS == "windows" &&
			runtime.GOARCH == "amd64" &&
			!benchmarkEnabled &&
			remoteExecutorReady.Load(),

		ToolCalling: runtime.GOOS == "windows" &&
			runtime.GOARCH == "amd64" &&
			!benchmarkEnabled &&
			remoteExecutorReady.Load(),

		ChatMessages: runtime.GOOS == "windows" &&
			runtime.GOARCH == "amd64" &&
			!benchmarkEnabled &&
			remoteExecutorReady.Load(),

		InferenceStreaming: runtime.GOOS == "windows" &&
			runtime.GOARCH == "amd64" &&
			!benchmarkEnabled &&
			remoteExecutorReady.Load() &&
			workerControlConnected(),

		InferenceExecution: runtime.GOOS == "windows" &&
			runtime.GOARCH == "amd64" &&
			!benchmarkEnabled &&
			remoteExecutorReady.Load(),

		RuntimeProvision: runtime.GOOS == "windows" &&
			runtime.GOARCH == "amd64" &&
			!benchmarkEnabled &&
			remoteExecutorReady.Load(),

		ProtocolVersion: 1,
		PrivateNetwork:  true,
		TCPBenchmark:    true,
		RemoteBenchmark: !benchmarkEnabled && remoteExecutorReady.Load(),
		ComputeReady:    false,
	}
}
