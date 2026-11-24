package main

import (
	"ai-cluster/protocol"
	"context"
	"log"
	"strings"
	"time"
)

var benchmarkEnabled bool

func (n *NetworkManager) benchmarkPeer(
	ctx context.Context,
	nodeID string,
	address string,
) protocol.ThroughputMeasurement {

	result := protocol.ThroughputMeasurement{
		NodeID:  nodeID,
		Address: address,
	}

	log.Printf(
		"TCP benchmark starting | %s | %s",
		nodeID, address,
	)

	result.Upload, _ = n.measureThroughput(
		ctx, address, true,
	)

	select {
	case <-ctx.Done():
		result.Download.Error = ctx.Err().Error()

	case <-time.After(2 * time.Second):
		result.Download, _ = n.measureThroughput(
			ctx, address, false,
		)
	}

	result.MeasuredAt = time.Now().UTC()

	recordThroughput(result)

	log.Printf(
		"THROUGHPUT | %s | %s | UP %.2f Mbps (%d bytes, complete=%t) | DOWN %.2f Mbps (%d bytes, complete=%t)",
		nodeID,
		address,
		result.Upload.Mbps,
		result.Upload.Bytes,
		result.Upload.Completed,
		result.Download.Mbps,
		result.Download.Bytes,
		result.Download.Completed,
	)

	if result.Upload.Error != "" {
		log.Printf(
			"Benchmark upload error | %s | %s",
			nodeID, result.Upload.Error,
		)
	}

	if result.Download.Error != "" {
		log.Printf(
			"Benchmark download error | %s | %s",
			nodeID, result.Download.Error,
		)
	}

	return result
}

func (n *NetworkManager) runThroughputBenchmarks(
	ctx context.Context,
) {
	select {
	case <-ctx.Done():
		return
	case <-time.After(10 * time.Second):
	}

	lc, err := n.server.LocalClient()
	if err != nil {
		log.Printf("Benchmark discovery: %v", err)
		return
	}

	statusCtx, cancel := context.WithTimeout(
		ctx, 5*time.Second,
	)

	status, err := lc.Status(statusCtx)
	cancel()

	if err != nil {
		log.Printf("Benchmark discovery: %v", err)
		return
	}

	for _, peer := range status.Peer {
		if ctx.Err() != nil {
			return
		}

		if !peer.Online ||
			!workerHostname.MatchString(peer.HostName) {
			continue
		}

		for _, ip := range peer.TailscaleIPs {
			if !ip.Is4() || ip.String() == n.Address {
				continue
			}

			n.benchmarkPeer(
				ctx,
				strings.TrimPrefix(
					peer.HostName, "cluster-",
				),
				ip.String(),
			)

			break
		}
	}

	log.Print("TCP benchmarks completed")
}
