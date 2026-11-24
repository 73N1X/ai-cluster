package main

import (
	"context"
	"log"
	"time"
)

var benchmarkEnabled bool

func (n *NetworkManager) runThroughputBenchmarks(
	ctx context.Context,
) {
	// Allow private network discovery to settle.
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

			log.Printf(
				"TCP benchmark starting | %s | %s",
				peer.HostName, ip.String(),
			)

			upload, err := n.measureThroughput(
				ctx, ip.String(), true,
			)

			if err != nil {
				log.Printf(
					"TCP benchmark unavailable | %s | %v",
					peer.HostName, err,
				)
				break
			}

			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
			}

			download, err := n.measureThroughput(
				ctx, ip.String(), false,
			)

			if err != nil {
				log.Printf(
					"TCP download benchmark failed | %s | %v",
					peer.HostName, err,
				)
				break
			}

			log.Printf(
				"THROUGHPUT | %s | %s | UP %.2f Mbps | DOWN %.2f Mbps",
				peer.HostName,
				ip.String(),
				upload,
				download,
			)

			break
		}
	}

	log.Print("TCP benchmarks completed")
}
