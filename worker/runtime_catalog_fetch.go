package main

import (
	"ai-cluster/protocol"
	"context"
	"fmt"
	"io"
	"net/http"
	"time"
)

const runtimeCatalogBase = "https://clusternode.prestapp.xyz/downloads/runtimes"

func fetchRuntimeCatalog(
	ctx context.Context,
) ([]byte, *protocol.RuntimeCatalog, error) {
	ctx, cancel := context.WithTimeout(
		ctx, 30*time.Second,
	)

	defer cancel()

	url := runtimeCatalogBase +
		"/" + updateChannel +
		"/catalog.json"

	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		url,
		nil,
	)

	if err != nil {
		return nil, nil, err
	}

	request.Header.Set(
		"Accept-Encoding",
		"identity",
	)

	response, err := artifactClient.Do(request)

	if err != nil {
		return nil, nil, err
	}

	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf(
			"runtime catalog HTTP %d",
			response.StatusCode,
		)
	}

	data, err := io.ReadAll(
		io.LimitReader(
			response.Body,
			maxRuntimeCatalogBytes+1,
		),
	)

	if err != nil {
		return nil, nil, err
	}

	if len(data) > maxRuntimeCatalogBytes {
		return nil, nil, fmt.Errorf(
			"runtime catalog exceeds limit",
		)
	}

	catalog, err := verifyRuntimeCatalog(data)

	if err != nil {
		return nil, nil, err
	}

	return data, catalog, nil
}

func findRuntimeDistribution(
	catalog *protocol.RuntimeCatalog,
	runtimeID string,
) (*protocol.RuntimeDistribution, error) {
	if !safeRuntimeFilename(runtimeID) {
		return nil, fmt.Errorf("invalid runtime ID")
	}

	for i := range catalog.Runtimes {
		if catalog.Runtimes[i].ID == runtimeID {
			return &catalog.Runtimes[i], nil
		}
	}

	return nil, fmt.Errorf(
		"runtime not present in authorized catalog",
	)
}
