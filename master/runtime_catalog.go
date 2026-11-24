package main

import (
	"ai-cluster/internal/runtimecatalog"
	"ai-cluster/internal/trust"
	"ai-cluster/protocol"
	"fmt"
	"io"
	"log"
	"os"
)

var masterRuntimeCatalog *protocol.RuntimeCatalog

func initMasterRuntimeCatalog() error {
	path := os.Getenv("CLUSTER_RUNTIME_CATALOG")

	if path == "" {
		log.Print(
			"Runtime catalog not configured",
		)

		return nil
	}

	channel := os.Getenv("CLUSTER_CHANNEL")

	if channel != "dev" &&
		channel != "stable" {
		return fmt.Errorf(
			"invalid runtime catalog channel",
		)
	}

	file, err := os.Open(path)

	if err != nil {
		return err
	}

	defer file.Close()

	data, err := io.ReadAll(
		io.LimitReader(
			file,
			runtimecatalog.MaxCatalogBytes+1,
		),
	)

	if err != nil {
		return err
	}

	if len(data) >
		runtimecatalog.MaxCatalogBytes {
		return fmt.Errorf(
			"runtime catalog exceeds size limit",
		)
	}

	key, err := trust.PublicKey()

	if err != nil {
		return err
	}

	catalog, err := runtimecatalog.Verify(
		data,
		key,
		channel,
	)

	if err != nil {
		return err
	}

	masterRuntimeCatalog = catalog

	log.Printf(
		"Runtime catalog loaded: sequence=%d | channel=%s | distributions=%d",
		catalog.Sequence,
		catalog.Channel,
		len(catalog.Runtimes),
	)

	for _, distribution := range catalog.Runtimes {
		log.Printf(
			"Authorized runtime: %s | CUDA=%d | min_driver=%d",
			distribution.ID,
			distribution.CUDAToolkit,
			distribution.MinCUDADriverAPI,
		)
	}

	return nil
}

func masterRuntimeDistribution(
	id string,
) *protocol.RuntimeDistribution {
	if masterRuntimeCatalog == nil {
		return nil
	}

	for i := range masterRuntimeCatalog.Runtimes {
		distribution :=
			&masterRuntimeCatalog.Runtimes[i]

		if distribution.ID == id {
			return distribution
		}
	}

	return nil
}

func selectNodeRuntime(
	node *protocol.Node,
) (*protocol.RuntimeDistribution, error) {
	if node == nil {
		return nil, fmt.Errorf(
			"node unavailable",
		)
	}

	preferred := ""

	if node.Compute != nil &&
		node.Compute.RuntimeReady {
		preferred = node.Compute.RuntimeID
	}

	return protocol.SelectRuntime(
		masterRuntimeCatalog,
		node.Compute,
		node.OS,
		node.Arch,
		preferred,
	)
}
