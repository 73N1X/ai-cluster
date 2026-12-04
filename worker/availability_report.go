package main

import (
	"ai-cluster/protocol"
	"sync/atomic"
)

var workerUpdateInstalling atomic.Bool

func populateWorkerAvailability(
	node *protocol.Node,
) {

	snapshot := workerAvailability.Snapshot()

	report := &protocol.WorkerAvailabilityReport{

		Accepting: snapshot.Accepting,

		Active: snapshot.Active,

		State: snapshot.State,

		Updating: workerUpdateInstalling.Load(),

		ChangedAt: snapshot.ChangedAt,

		Reasons: make(
			[]string, 0, len(snapshot.Blocks)+1,
		),
	}

	for _, block := range snapshot.Blocks {

		reason := string(block.Reason)

		if protocol.ValidWorkerAvailabilityReason(
			reason,
		) {

			report.Reasons = append(
				report.Reasons, reason,
			)
		}
	}

	if len(node.GPUs) == 0 {

		report.Accepting = false

		report.Reasons = append(
			report.Reasons, "no_gpu",
		)

		if report.State == "available" ||
			report.State == "computing" {

			report.State = "unavailable"
		}
	}

	if report.Updating {
		report.Accepting = false
		if report.State == "available" ||
			report.State == "computing" {
			report.State = "maintenance"
		}
	}

	node.Available = report.Accepting

	node.Availability = report
}
