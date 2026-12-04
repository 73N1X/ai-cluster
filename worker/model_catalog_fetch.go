package main

import (
	"ai-cluster/protocol"
	"context"
	"fmt"
	"io"
	"net/http"
	"time"
)

const modelCatalogBase = "https://clusternode.prestapp.xyz/downloads/models"

var modelCatalogClient = &http.Client{
	Transport: newUpdateTransport(),

	Timeout: 30 * time.Second,

	CheckRedirect: func(
		*http.Request,
		[]*http.Request,
	) error {
		return http.ErrUseLastResponse
	},
}

func fetchModelCatalog(
	ctx context.Context,
) ([]byte, *protocol.ModelCatalog, error) {
	ctx, cancel := context.WithTimeout(
		ctx, 30*time.Second,
	)

	defer cancel()

	if updateChannel != "dev" &&
		updateChannel != "stable" {
		return nil, nil, fmt.Errorf(
			"invalid model catalog channel",
		)
	}

	address := modelCatalogBase +
		"/" + updateChannel +
		"/catalog.json"

	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		address,
		nil,
	)

	if err != nil {
		return nil, nil, err
	}

	request.Header.Set(
		"Accept-Encoding", "identity",
	)

	response, err := modelCatalogClient.Do(request)

	if err != nil {
		return nil, nil, err
	}

	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf(
			"model catalog HTTP status: %d",
			response.StatusCode,
		)
	}

	if response.ContentLength >
		maxModelCatalogBytes {
		return nil, nil, fmt.Errorf(
			"model catalog exceeds size limit",
		)
	}

	data, err := io.ReadAll(
		io.LimitReader(
			response.Body,
			maxModelCatalogBytes+1,
		),
	)

	if err != nil {
		return nil, nil, err
	}

	if len(data) > maxModelCatalogBytes {
		return nil, nil, fmt.Errorf(
			"model catalog exceeds size limit",
		)
	}

	catalog, err := verifyModelCatalog(data)

	if err != nil {
		return nil, nil, err
	}

	return data, catalog, nil
}
