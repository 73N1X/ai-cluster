package main

import (
	"ai-cluster/protocol"
	"fmt"
	"math"
	"time"
)

func validateTransfer(
	result protocol.TransferMeasurement,
) error {
	const expectedBytes = 8 * 1024 * 1024

	if result.Bytes < 0 ||
		result.Bytes > expectedBytes {
		return fmt.Errorf("invalid transferred bytes")
	}

	if result.DurationMS < 0 ||
		result.DurationMS > 120000 {
		return fmt.Errorf("invalid transfer duration")
	}

	if math.IsNaN(result.Mbps) ||
		math.IsInf(result.Mbps, 0) ||
		result.Mbps < 0 ||
		result.Mbps > 1000000 {
		return fmt.Errorf("invalid throughput")
	}

	if len(result.Error) > 512 {
		return fmt.Errorf("transfer error too large")
	}

	if result.Completed &&
		(result.Bytes != expectedBytes ||
			result.Error != "") {
		return fmt.Errorf("invalid completed transfer")
	}

	return nil
}

func validateThroughputTelemetry(
	node *protocol.Node,
) error {

	if node.Network == nil {
		return nil
	}

	measurements := node.Network.Throughput

	if len(measurements) > 32 {
		return fmt.Errorf("too many throughput measurements")
	}

	if len(measurements) > 0 &&
		(node.Capabilities == nil ||
			!node.Capabilities.TCPBenchmark) {
		return fmt.Errorf("missing TCP benchmark capability")
	}

	seen := make(map[string]bool)

	for _, measurement := range measurements {
		if !telemetryNodeID.MatchString(measurement.NodeID) ||
			measurement.NodeID == node.ID ||
			seen[measurement.NodeID] {
			return fmt.Errorf("invalid throughput peer")
		}

		seen[measurement.NodeID] = true

		if !validNetworkAddress(measurement.Address) ||
			measurement.Address == node.Network.Address {
			return fmt.Errorf("invalid throughput address")
		}

		if measurement.MeasuredAt.IsZero() ||
			measurement.MeasuredAt.After(
				time.Now().Add(5*time.Minute),
			) {
			return fmt.Errorf("invalid throughput timestamp")
		}

		if err := validateTransfer(
			measurement.Upload,
		); err != nil {
			return err
		}

		if err := validateTransfer(
			measurement.Download,
		); err != nil {
			return err
		}
	}

	return nil
}
