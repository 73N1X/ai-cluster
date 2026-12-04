package modelmemorycatalog

import (
	"ai-cluster/internal/modelcatalog"
	"ai-cluster/protocol"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const MaxStateBytes = MaxCatalogBytes + 4096

type StoredCatalog struct {
	State   State           `json:"state"`
	Catalog json.RawMessage `json:"catalog"`
}

type ReplaceFile func(source, destination string) error

var storeGate = make(chan struct{}, 1)

func readStoredCatalog(
	path string,
) (*StoredCatalog, error) {

	info, err := os.Lstat(path)

	if err != nil {
		return nil, err
	}

	if !info.Mode().IsRegular() ||
		info.Size() <= 0 ||
		info.Size() > MaxStateBytes {

		return nil, fmt.Errorf(
			"invalid persisted memory catalog file",
		)
	}

	file, err := os.Open(path)

	if err != nil {
		return nil, err
	}

	defer file.Close()

	raw, err := io.ReadAll(
		io.LimitReader(file, MaxStateBytes+1),
	)

	if err != nil {
		return nil, err
	}

	if len(raw) > MaxStateBytes {

		return nil, fmt.Errorf(
			"persisted memory catalog exceeds limit",
		)
	}

	var record StoredCatalog

	if err := modelcatalog.DecodeJSON(
		raw, &record,
	); err != nil {

		return nil, err
	}

	if err := ValidateState(
		record.State,
	); err != nil {

		return nil, err
	}

	if len(record.Catalog) == 0 ||
		len(record.Catalog) > MaxCatalogBytes {

		return nil, fmt.Errorf(
			"invalid persisted memory catalog envelope",
		)
	}

	return &record, nil
}

// Load verifies the signature and model identity again.
// Persisted state alone is not sufficient for execution.
func Load(
	path string,
	key ed25519.PublicKey,
	channel string,
	models *protocol.ModelCatalog,
) (*protocol.ModelMemoryCatalog, State, error) {

	record, err := readStoredCatalog(path)

	if err != nil {
		return nil, State{}, err
	}

	catalog, state, err := VerifyWithState(
		record.Catalog,
		key,
		channel,
		models,
	)

	if err != nil {
		return nil, State{}, err
	}

	if state != record.State {

		return nil, State{}, fmt.Errorf(
			"persisted memory catalog state mismatch",
		)
	}

	return catalog, state, nil
}

// Accept persists the authenticated envelope and its
// acceptance state as one atomic file.
func Accept(
	ctx context.Context,
	path string,
	raw []byte,
	key ed25519.PublicKey,
	channel string,
	models *protocol.ModelCatalog,
	replace ReplaceFile,
) (*protocol.ModelMemoryCatalog, State, error) {

	if replace == nil {

		return nil, State{}, fmt.Errorf(
			"missing atomic replacement function",
		)
	}

	catalog, next, err := VerifyWithState(
		raw, key, channel, models,
	)

	if err != nil {
		return nil, State{}, err
	}

	select {

	case storeGate <- struct{}{}:

		defer func() {
			<-storeGate
		}()

	case <-ctx.Done():
		return nil, State{}, ctx.Err()
	}

	if err := ctx.Err(); err != nil {
		return nil, State{}, err
	}

	previous, err := readStoredCatalog(path)

	if err == nil {

		if err := CheckTransition(
			&previous.State,
			next,
		); err != nil {

			return nil, State{}, err
		}

		if previous.State == next {

			return Load(
				path, key, channel, models,
			)
		}

	} else if !os.IsNotExist(err) {

		return nil, State{}, err
	}

	directory := filepath.Dir(path)

	if err := os.MkdirAll(
		directory, 0700,
	); err != nil {

		return nil, State{}, err
	}

	record := StoredCatalog{
		State:   next,
		Catalog: json.RawMessage(raw),
	}

	encoded, err := json.Marshal(record)

	if err != nil {
		return nil, State{}, err
	}

	if len(encoded) > MaxStateBytes {

		return nil, State{}, fmt.Errorf(
			"memory catalog state exceeds limit",
		)
	}

	temporary, err := os.CreateTemp(
		directory,
		".memory-catalog-",
	)

	if err != nil {
		return nil, State{}, err
	}

	defer os.Remove(temporary.Name())
	defer temporary.Close()

	if _, err := temporary.Write(encoded); err != nil {
		return nil, State{}, err
	}

	if err := temporary.Sync(); err != nil {
		return nil, State{}, err
	}

	if err := temporary.Close(); err != nil {
		return nil, State{}, err
	}

	if err := ctx.Err(); err != nil {
		return nil, State{}, err
	}

	if err := replace(
		temporary.Name(), path,
	); err != nil {

		return nil, State{}, err
	}

	return catalog, next, nil
}
