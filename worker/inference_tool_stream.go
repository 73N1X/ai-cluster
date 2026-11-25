package main

import "ai-cluster/protocol"

type inferenceToolDeltaSink func(
	[]protocol.InferenceToolCallDelta,
) error

type inferenceToolDeltaContextKey struct{}
