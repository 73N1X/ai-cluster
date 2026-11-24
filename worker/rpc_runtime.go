package main

import (
	"ai-cluster/protocol"
	"context"
	"fmt"
	"path/filepath"
)

const rpcServerFilename = "ggml-rpc-server.exe"

func runtimeSupportsRPC(
	distribution *protocol.RuntimeDistribution,
) bool {
	return protocol.RuntimeSupportsDistributedRPC(distribution)
}

func resolveRPCRuntime(
	ctx context.Context,
	dataDir string,
	runtimeID string,
) (*protocol.RuntimeDistribution, string, error) {

	if runtimeID == "" {
		return nil, "", fmt.Errorf(
			"missing RPC runtime identity",
		)
	}

	distribution, directory, err :=
		loadInstalledRuntimeRegistry(
			ctx, dataDir, runtimeID,
		)

	if err != nil {
		return nil, "", err
	}

	if distribution == nil ||
		distribution.ID != runtimeID ||
		!runtimeSupportsRPC(distribution) {

		return nil, "", fmt.Errorf(
			"unauthorized RPC runtime",
		)
	}

	if err := verifyInstalledRuntime(
		ctx, directory, distribution,
	); err != nil {

		return nil, "", err
	}

	directory, err = filepath.Abs(directory)

	if err != nil {
		return nil, "", err
	}

	return distribution, directory, nil
}
