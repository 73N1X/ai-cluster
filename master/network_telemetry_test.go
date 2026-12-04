package main

import (
	"ai-cluster/protocol"
	"testing"
)

func TestLegacyWorkerTelemetry(t *testing.T) {
	node := protocol.Node{}

	if err := validateNetworkTelemetry(&node); err != nil {
		t.Fatal(err)
	}
}

func TestValidWorkerTelemetry(t *testing.T) {
	node := protocol.Node{
		Capabilities: &protocol.WorkerCapabilities{
			ProtocolVersion: 1,
			PrivateNetwork:  true,
			TCPBenchmark:    true,
		},
		Network: &protocol.NetworkTelemetry{
			Connected:      true,
			Address:        "100.76.43.81",
			BenchmarkReady: true,
		},
	}

	if err := validateNetworkTelemetry(&node); err != nil {
		t.Fatal(err)
	}
}

func TestInvalidNetworkAddress(t *testing.T) {
	for _, address := range []string{
		"127.0.0.1",
		"192.168.1.1",
		"8.8.8.8",
		"invalid",
		"100.128.0.1",
	} {
		if validNetworkAddress(address) {
			t.Fatalf("Accepted invalid address: %s", address)
		}
	}
}

func TestDisconnectedWorkerTelemetry(t *testing.T) {
	node := protocol.Node{
		Capabilities: &protocol.WorkerCapabilities{
			ProtocolVersion: 1,
		},
		Network: &protocol.NetworkTelemetry{
			Connected:      false,
			Address:        "100.76.43.81",
			BenchmarkReady: true,
		},
	}

	if err := validateNetworkTelemetry(&node); err != nil {
		t.Fatal(err)
	}

	if node.Network.Address != "" ||
		node.Network.BenchmarkReady {
		t.Fatal("Disconnected node retained active services")
	}
}
