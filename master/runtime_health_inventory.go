package main

import (
	"ai-cluster/protocol"
	"time"
)

func normalizeInstalledRuntimeTelemetry(
	node *protocol.Node,
) {

	if node == nil || node.Compute == nil {
		return
	}

	compute := node.Compute

	if len(compute.Runtimes) > 16 {

		compute.Runtimes = nil
		return
	}

	now := time.Now().UTC()

	seen := make(map[string]bool)

	runtimes := make(
		[]protocol.InstalledRuntimeTelemetry,
		0,
		len(compute.Runtimes),
	)

	for _, state := range compute.Runtimes {

		if seen[state.ID] ||
			state.MeasuredAt.IsZero() ||
			state.MeasuredAt.After(now.Add(5*time.Minute)) ||
			now.Sub(state.MeasuredAt) > 10*time.Minute {

			continue
		}

		distribution := masterRuntimeDistribution(
			state.ID,
		)

		if distribution == nil ||
			distribution.Backend != state.Backend ||
			distribution.Version != state.Version {

			continue
		}

		if !protocol.RuntimeHardwareCompatible(
			distribution,
			compute,
			node.OS,
			node.Arch,
		) {

			state.Ready = false
		}

		seen[state.ID] = true

		runtimes = append(runtimes, state)
	}

	compute.Runtimes = runtimes
}
