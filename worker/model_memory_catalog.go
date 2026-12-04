package main

import (
	"ai-cluster/internal/modelmemorycatalog"
	"ai-cluster/internal/trust"
	"ai-cluster/protocol"
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

var workerMemoryCatalog struct {
	sync.RWMutex

	Catalog *protocol.ModelMemoryCatalog
	State   modelmemorycatalog.State
}

func workerMemoryCatalogState() modelmemorycatalog.State {

	workerMemoryCatalog.RLock()
	defer workerMemoryCatalog.RUnlock()

	return workerMemoryCatalog.State
}

func workerModelMemoryProfile(
	model *protocol.ModelDistribution,
) (*protocol.ModelDistribution, error) {

	workerMemoryCatalog.RLock()
	defer workerMemoryCatalog.RUnlock()

	result, _, err := modelmemorycatalog.ApplyProfile(
		workerMemoryCatalog.Catalog,
		model,
	)

	return result, err
}

func fetchWorkerMemoryCatalog(
	ctx context.Context,
) ([]byte, error) {

	if updateChannel != "dev" &&
		updateChannel != "stable" {

		return nil, fmt.Errorf("invalid memory catalog channel")
	}

	address := modelCatalogBase +
		"/" + updateChannel +
		"/memory-catalog.json"

	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		address,
		nil,
	)

	if err != nil {
		return nil, err
	}

	request.Header.Set(
		"Accept-Encoding", "identity",
	)

	response, err := modelCatalogClient.Do(request)

	if err != nil {
		return nil, err
	}

	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {

		return nil, fmt.Errorf(
			"memory catalog HTTP status: %d",
			response.StatusCode,
		)
	}

	if response.ContentLength >
		modelmemorycatalog.MaxCatalogBytes {

		return nil, fmt.Errorf(
			"memory catalog exceeds limit",
		)
	}

	raw, err := io.ReadAll(
		io.LimitReader(
			response.Body,
			modelmemorycatalog.MaxCatalogBytes+1,
		),
	)

	if err != nil {
		return nil, err
	}

	if len(raw) == 0 ||
		len(raw) > modelmemorycatalog.MaxCatalogBytes {

		return nil, fmt.Errorf(
			"invalid memory catalog size",
		)
	}

	return raw, nil
}

func synchronizeWorkerMemoryCatalog(
	ctx context.Context,
	dataDir string,
) error {

	ctx, cancel := context.WithTimeout(
		ctx, 90*time.Second,
	)

	defer cancel()

	// Authenticate the distribution catalog without
	// advancing its independent acceptance state.

	_, models, err := fetchModelCatalog(ctx)

	if err != nil {
		return err
	}

	key, err := trust.PublicKey()

	if err != nil {
		return err
	}

	path := filepath.Join(
		dataDir,
		"models",
		"memory-catalogs",
		updateChannel,
		"accepted.json",
	)

	raw, fetchErr := fetchWorkerMemoryCatalog(ctx)

	var catalog *protocol.ModelMemoryCatalog

	var state modelmemorycatalog.State

	if fetchErr == nil {

		catalog, state, err =
			modelmemorycatalog.Accept(
				ctx,
				path,
				raw,
				key,
				updateChannel,
				models,
				replaceRuntimeCatalogState,
			)

		if err != nil {
			return err
		}

	} else {

		catalog, state, err =
			modelmemorycatalog.Load(
				path,
				key,
				updateChannel,
				models,
			)

		if os.IsNotExist(err) {
			return fetchErr
		}

		if err != nil {
			return err
		}
	}

	workerMemoryCatalog.Lock()
	defer workerMemoryCatalog.Unlock()

	if workerMemoryCatalog.Catalog != nil {

		if workerMemoryCatalog.State != state {

			return fmt.Errorf(
				"memory catalog already pinned for process lifetime",
			)
		}

		return nil
	}

	workerMemoryCatalog.Catalog = catalog
	workerMemoryCatalog.State = state

	log.Printf(
		"Model memory catalog ready: sequence=%d | profiles=%d | sha256=%s",
		state.Sequence,
		len(catalog.Profiles),
		state.SHA256,
	)

	return nil
}

func initializeWorkerMemoryCatalog(
	ctx context.Context,
	dataDir string,
) {

	if updateChannel != "dev" {
		return
	}

	err := synchronizeWorkerMemoryCatalog(
		ctx,
		dataDir,
	)

	if err != nil {

		log.Printf(
			"Model memory catalog unavailable; using legacy policy until restart: %v",
			err,
		)
	}
}
