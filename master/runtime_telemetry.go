package main

import (
	"ai-cluster/protocol"
	"time"
)

func normalizeRuntimeTelemetry(
	node *protocol.Node,
) {
	compute := node.Compute

	if compute == nil {
		return
	}

	distribution := masterRuntimeDistribution(
		compute.RuntimeID,
	)

	ready := compute.RuntimeReady &&
		distribution != nil &&
		compute.RuntimeMeasuredAt != nil

	if ready {
		now := time.Now().UTC()
		measured := *compute.RuntimeMeasuredAt

		ready = !measured.IsZero() &&
			!measured.After(now.Add(5*time.Minute)) &&
			now.Sub(measured) <= 10*time.Minute &&
			compute.RuntimeVersion == distribution.Version &&
			protocol.RuntimeHardwareCompatible(
				distribution,
				compute,
				node.OS,
				node.Arch,
			)
	}

	compute.RuntimeReady = ready

	if !ready {
		compute.RuntimeID = ""
		compute.RuntimeVersion = ""
		compute.RuntimeMeasuredAt = nil
	}
}
