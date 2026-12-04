package main

import (
	"ai-cluster/protocol"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

func verifyRuntimeCatalogStateEnvelope(
	state *runtimeCatalogState,
) error {

	if state == nil ||
		state.Sequence == 0 ||
		!validArtifactHash(state.SHA256) ||
		len(state.Catalog) == 0 {

		return fmt.Errorf(
			"invalid accepted runtime catalog state",
		)
	}

	catalog, err := verifyRuntimeCatalog(state.Catalog)

	if err != nil {
		return err
	}

	if catalog.Sequence != state.Sequence {
		return fmt.Errorf(
			"accepted runtime catalog sequence mismatch",
		)
	}

	var envelope struct {
		Payload   string `json:"payload"`
		Signature string `json:"signature"`
	}

	if err := json.Unmarshal(
		state.Catalog,
		&envelope,
	); err != nil {
		return err
	}

	payload, err := base64.StdEncoding.DecodeString(
		envelope.Payload,
	)

	if err != nil {
		return err
	}

	digest := sha256.Sum256(payload)

	if hex.EncodeToString(digest[:]) != state.SHA256 {
		return fmt.Errorf(
			"accepted runtime catalog hash mismatch",
		)
	}

	return nil
}

func readAcceptedRuntimeCatalog(
	dataDir string,
	channel string,
) ([]byte, *protocol.RuntimeCatalog, error) {

	if channel != "dev" && channel != "stable" {
		return nil, nil, fmt.Errorf(
			"invalid runtime catalog channel",
		)
	}

	path := filepath.Join(
		dataDir,
		"runtimes",
		"catalogs",
		channel,
		"accepted.json",
	)

	file, err := os.Open(path)

	if err != nil {
		return nil, nil, err
	}

	defer file.Close()

	raw, err := io.ReadAll(
		io.LimitReader(
			file,
			maxRuntimeCatalogStateBytes+1,
		),
	)

	if err != nil {
		return nil, nil, err
	}

	if len(raw) > maxRuntimeCatalogStateBytes {
		return nil, nil, fmt.Errorf(
			"accepted catalog state exceeds limit",
		)
	}

	var state runtimeCatalogState

	if err := decodeStrictRuntimeJSON(
		raw,
		&state,
	); err != nil {
		return nil, nil, err
	}

	if err := verifyRuntimeCatalogStateEnvelope(
		&state,
	); err != nil {
		return nil, nil, err
	}

	catalog, err := verifyRuntimeCatalog(state.Catalog)

	if err != nil {
		return nil, nil, err
	}

	if catalog.Channel != channel {
		return nil, nil, fmt.Errorf(
			"accepted catalog channel mismatch",
		)
	}

	return state.Catalog, catalog, nil
}
