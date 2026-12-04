package main

import (
	"ai-cluster/protocol"
	"fmt"
	"math"
	"net/netip"
	"regexp"
	"time"
)

var telemetryNodeID = regexp.MustCompile(
	`^[a-f0-9]{32}$`,
)

var privateNetworkPrefix = netip.MustParsePrefix(
	"100.64.0.0/10",
)

func validNetworkAddress(value string) bool {
	address, err := netip.ParseAddr(value)

	return err == nil &&
		address.Is4() &&
		privateNetworkPrefix.Contains(address)
}

func validateNetworkTelemetry(node *protocol.Node) error {
	if node.Capabilities == nil {
		if node.Network != nil {
			return fmt.Errorf("missing worker capabilities")
		}

		return nil
	}

	capabilities := node.Capabilities

	if capabilities.ExtendedToolInput &&
		!capabilities.ToolCalling {
		return fmt.Errorf("extended tool input requires tool calling")
	}

	if capabilities.ToolCalling &&
		(!capabilities.ChatMessages ||
			!capabilities.InferenceExecution) {

		return fmt.Errorf("invalid tool calling capability")
	}

	if (capabilities.ChatMessages ||
		capabilities.InferenceStreaming) &&
		!capabilities.InferenceExecution {
		return fmt.Errorf("invalid chat inference capabilities")
	}

	if capabilities.InferenceStreaming &&
		!capabilities.ChatMessages {
		return fmt.Errorf("streaming requires chat capability")
	}

	if capabilities.DistributedInference &&
		(!capabilities.MultiGPUExecution ||
			!capabilities.InferenceExecution ||
			!capabilities.GPUSelection ||
			!capabilities.PrivateNetwork ||
			node.OS != "windows" ||
			node.Arch != "amd64") {

		return fmt.Errorf(
			"invalid distributed inference capability",
		)
	}

	if capabilities.LocalModelSharding &&
		(!capabilities.MultiGPUExecution ||
			!capabilities.InferenceExecution ||
			!capabilities.GPUSelection ||
			node.OS != "windows" ||
			node.Arch != "amd64") {

		return fmt.Errorf(
			"invalid local model sharding capability",
		)
	}

	if capabilities.MultiGPUExecution &&
		(!capabilities.InferenceExecution ||
			!capabilities.GPUSelection ||
			node.OS != "windows" ||
			node.Arch != "amd64") {

		return fmt.Errorf(
			"invalid multi-GPU execution capability",
		)
	}

	if capabilities.ProtocolVersion != 1 {
		return fmt.Errorf("unsupported telemetry protocol")
	}

	if node.Network == nil {
		return nil
	}

	network := node.Network

	if !network.Connected {
		network.Address = ""
		network.BenchmarkReady = false
		network.Peers = nil
		network.Throughput = nil
		network.UpdatedAt = time.Now().UTC()
		return nil
	}

	if !capabilities.PrivateNetwork {
		return fmt.Errorf("private network capability missing")
	}

	if !validNetworkAddress(network.Address) {
		return fmt.Errorf("invalid private address")
	}

	if network.BenchmarkReady &&
		!capabilities.TCPBenchmark {
		return fmt.Errorf("invalid benchmark capability")
	}

	if len(network.Peers) > 100 {
		return fmt.Errorf("too many peer measurements")
	}

	seen := make(map[string]bool)
	now := time.Now().UTC()

	for _, peer := range network.Peers {
		if !telemetryNodeID.MatchString(peer.NodeID) ||
			peer.NodeID == node.ID ||
			seen[peer.NodeID] {
			return fmt.Errorf("invalid peer identity")
		}

		seen[peer.NodeID] = true

		if !validNetworkAddress(peer.Address) ||
			peer.Address == network.Address {
			return fmt.Errorf("invalid peer address")
		}

		if math.IsNaN(peer.LatencyMS) ||
			math.IsInf(peer.LatencyMS, 0) ||
			peer.LatencyMS < 0 ||
			peer.LatencyMS > 60000 {
			return fmt.Errorf("invalid peer latency")
		}

		switch peer.Route {
		case "DIRECT", "DERP", "PEER-RELAY", "UNKNOWN":
		default:
			return fmt.Errorf("invalid peer route")
		}

		if peer.MeasuredAt.IsZero() ||
			peer.MeasuredAt.After(now.Add(5*time.Minute)) {
			return fmt.Errorf("invalid measurement timestamp")
		}
	}

	// Server receipt timestamp.
	if err := validateThroughputTelemetry(node); err != nil {
		return err
	}

	network.UpdatedAt = now

	return nil
}
