package main

import (
	"ai-cluster/protocol"
	"context"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func modelInstallTestData() []byte {
	data := make([]byte, 4096)

	copy(data[:4], []byte("GGUF"))

	binary.LittleEndian.PutUint32(
		data[4:8], 3,
	)

	binary.LittleEndian.PutUint64(
		data[8:16], 339,
	)

	binary.LittleEndian.PutUint64(
		data[16:24], 29,
	)

	return data
}

func TestModelTransactionalInstall(t *testing.T) {
	ctx := context.Background()

	directory := t.TempDir()

	model := validTestModel()

	data := modelInstallTestData()

	model.Files[0].Size = int64(len(data))
	model.Files[0].SHA256 = runtimeTestHash(data)

	model.DownloadBytes = int64(len(data))
	model.RequiredDiskBytes = int64(len(data)) * 2

	cached := filepath.Join(
		directory, "cached.gguf",
	)

	if err := os.WriteFile(
		cached, data, 0600,
	); err != nil {
		t.Fatal(err)
	}

	calls := 0

	downloader := func(
		ctx context.Context,
		model protocol.ModelDistribution,
		artifact protocol.ModelArtifact,
		dir string,
	) (string, error) {
		calls++
		return cached, nil
	}

	installed, err := installModelWithDownloader(
		ctx,
		directory,
		model,
		downloader,
	)

	if err != nil {
		t.Fatal(err)
	}

	entry := filepath.Join(
		installed,
		model.EntryFile,
	)

	sourceInfo, err := os.Stat(cached)

	if err != nil {
		t.Fatal(err)
	}

	targetInfo, err := os.Stat(entry)

	if err != nil {
		t.Fatal(err)
	}

	if !os.SameFile(sourceInfo, targetInfo) {
		t.Fatal("Model data physically duplicated")
	}

	if err := verifyInstalledModel(
		ctx, installed, model,
	); err != nil {
		t.Fatal(err)
	}

	t.Log("Transactional model installation completed")
	t.Log("GGUF header verified")
	t.Log("Model file SHA256 verified")
	t.Log("Hard link verified")

	reused, err := installModelWithDownloader(
		ctx,
		directory,
		model,
		downloader,
	)

	if err != nil ||
		reused != installed ||
		calls != 1 {
		t.Fatal("Verified installation not reused")
	}

	t.Log("Existing installation reused")

	unexpected := filepath.Join(
		installed,
		"unexpected.txt",
	)

	if err := os.WriteFile(
		unexpected,
		[]byte("unexpected"),
		0600,
	); err != nil {
		t.Fatal(err)
	}

	if err := verifyInstalledModel(
		ctx,
		installed,
		model,
	); err == nil {
		t.Fatal("Unexpected model file accepted")
	}

	t.Log("Unexpected inventory rejected")

	if err := os.Remove(unexpected); err != nil {
		t.Fatal(err)
	}

	// Modifying either hard link modifies the
	// underlying physical file.
	data[len(data)-1] ^= 1

	if err := os.WriteFile(
		cached, data, 0600,
	); err != nil {
		t.Fatal(err)
	}

	if err := verifyInstalledModel(
		ctx,
		installed,
		model,
	); err == nil {
		t.Fatal("Modified model accepted")
	}

	t.Log("Modified model rejected")
}

func TestModelInstallFailureAtomicity(t *testing.T) {
	directory := t.TempDir()

	model := validTestModel()

	downloader := func(
		context.Context,
		protocol.ModelDistribution,
		protocol.ModelArtifact,
		string,
	) (string, error) {
		return "", fmt.Errorf(
			"simulated transfer interruption",
		)
	}

	_, err := installModelWithDownloader(
		context.Background(),
		directory,
		model,
		downloader,
	)

	if err == nil {
		t.Fatal("Failed model installation accepted")
	}

	destination := installedModelDirectory(
		directory, model,
	)

	if _, err := os.Lstat(destination); !os.IsNotExist(err) {
		t.Fatal("Incomplete installation activated")
	}

	entries, err := os.ReadDir(
		filepath.Dir(destination),
	)

	if err != nil {
		t.Fatal(err)
	}

	if len(entries) != 0 {
		t.Fatal("Incomplete staging directory retained")
	}

	t.Log("Failed installation not activated")
	t.Log("Staging directory cleaned")
}
