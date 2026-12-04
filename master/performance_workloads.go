package main

import "ai-cluster/protocol"

func performanceWorkloadsForNode(
	node *protocol.Node,
) []protocol.PerformanceWorkload {

	if node == nil || node.Capabilities == nil {
		return nil
	}

	workloads := protocol.PerformanceWorkloads()

	if !node.Capabilities.ProgressivePerformance ||
		!node.Capabilities.ChatMessages {

		return workloads[:1]
	}

	return workloads
}
