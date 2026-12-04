//go:build !windows || !amd64

package main

import (
	"ai-cluster/protocol"
	"time"
)

func probeCUDA() protocol.ComputeTelemetry {
	return protocol.ComputeTelemetry{
		MeasuredAt: time.Now().UTC(),
		Error:      "Native CUDA probing not implemented for this platform",
	}
}
