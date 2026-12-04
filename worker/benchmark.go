package main

import (
	"ai-cluster/protocol"
	"context"
	"log"
	"regexp"
	"strings"
	"time"

	"tailscale.com/tailcfg"
)

var workerHostname = regexp.MustCompile(
	`^cluster-[a-f0-9]{32}$`,
)

func (n *NetworkManager) runDiagnostics(ctx context.Context) {
	ticker := time.NewTicker(60 * time.Second)
	defer ticker.Stop()

	for {
		n.probePeers(ctx)

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (n *NetworkManager) probePeers(ctx context.Context) {
	lc, err := n.server.LocalClient()
	if err != nil {
		log.Printf("Network diagnostics: %v", err)
		return
	}

	statusCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	status, err := lc.Status(statusCtx)
	cancel()

	if err != nil {
		return
	}

	for _, peer := range status.Peer {
		if ctx.Err() != nil {
			return
		}

		if !peer.Online || !workerHostname.MatchString(peer.HostName) {
			continue
		}

		for _, ip := range peer.TailscaleIPs {
			if !ip.Is4() || ip.String() == n.Address {
				continue
			}

			for attempt := 0; attempt < 3; attempt++ {
				pingCtx, stop := context.WithTimeout(
					ctx, 4*time.Second,
				)

				result, err := lc.Ping(
					pingCtx, ip, tailcfg.PingDisco,
				)

				stop()

				if err != nil || result == nil || result.Err != "" {
					continue
				}

				mode := "UNKNOWN"

				switch {
				case result.Endpoint != "":
					mode = "DIRECT"
				case result.PeerRelay != "":
					mode = "PEER-RELAY"
				case result.DERPRegionID != 0:
					mode = "DERP"
				}

				log.Printf(
					"P2P | %s | %s | %.2f ms | %s",
					peer.HostName,
					ip.String(),
					result.LatencySeconds*1000,
					mode,
				)

				recordPeerLink(protocol.PeerLink{
					NodeID:     strings.TrimPrefix(peer.HostName, "cluster-"),
					Address:    ip.String(),
					LatencyMS:  result.LatencySeconds * 1000,
					Route:      mode,
					MeasuredAt: time.Now().UTC(),
				})

				if mode == "DIRECT" {
					break
				}
			}

			break
		}
	}
}
