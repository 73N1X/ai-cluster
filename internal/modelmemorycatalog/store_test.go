package modelmemorycatalog

import (
	"context"
	"crypto/ed25519"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestPersistentMemoryCatalog(t *testing.T) {

	models, catalog := fixtures()

	public, private, err :=
		ed25519.GenerateKey(nil)

	if err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(
		t.TempDir(),
		"accepted.json",
	)

	ctx := context.Background()

	firstRaw := signedEnvelope(
		t, catalog, private, signatureDomain,
	)

	_, first, err := Accept(
		ctx, path, firstRaw,
		public, "dev", models, os.Rename,
	)

	if err != nil {
		t.Fatal(err)
	}

	_, loaded, err := Load(
		path, public, "dev", models,
	)

	if err != nil || loaded != first {

		t.Fatalf(
			"persisted catalog recovery failed: %v",
			err,
		)
	}

	_, same, err := Accept(
		ctx, path, firstRaw,
		public, "dev", models, os.Rename,
	)

	if err != nil || same != first {

		t.Fatal("same catalog not accepted")
	}

	catalog.Profiles[0].
		MemoryProfile.KVBytesPerToken++

	conflicting := signedEnvelope(
		t, catalog, private, signatureDomain,
	)

	if _, _, err := Accept(
		ctx, path, conflicting,
		public, "dev", models, os.Rename,
	); err == nil {

		t.Fatal("conflicting catalog accepted")
	}

	catalog.Sequence++

	secondRaw := signedEnvelope(
		t, catalog, private, signatureDomain,
	)

	// Simulate an unsuccessful atomic replacement.
	failure := func(source, destination string) error {

		return fmt.Errorf("simulated replacement failure")
	}

	if _, _, err := Accept(
		ctx, path, secondRaw,
		public, "dev", models, failure,
	); err == nil {

		t.Fatal("replacement failure ignored")
	}

	_, unchanged, err := Load(
		path, public, "dev", models,
	)

	if err != nil || unchanged != first {

		t.Fatal("failed update damaged existing catalog")
	}

	_, second, err := Accept(
		ctx, path, secondRaw,
		public, "dev", models, os.Rename,
	)

	if err != nil ||
		second.Sequence != first.Sequence+1 {

		t.Fatalf("catalog update failed: %v", err)
	}

	if _, _, err := Accept(
		ctx, path, firstRaw,
		public, "dev", models, os.Rename,
	); err == nil {

		t.Fatal("persisted downgrade accepted")
	}

	_, final, err := Load(
		path, public, "dev", models,
	)

	if err != nil || final != second {

		t.Fatal("downgrade modified accepted catalog")
	}
}

func TestMemoryCatalogCanceledAcceptance(t *testing.T) {

	models, catalog := fixtures()

	public, private, err :=
		ed25519.GenerateKey(nil)

	if err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(
		t.TempDir(),
		"accepted.json",
	)

	ctx, cancel := context.WithCancel(
		context.Background(),
	)

	cancel()

	raw := signedEnvelope(
		t, catalog, private, signatureDomain,
	)

	if _, _, err := Accept(
		ctx, path, raw,
		public, "dev", models, os.Rename,
	); err == nil {

		t.Fatal("canceled acceptance succeeded")
	}

	if _, err := os.Stat(path); !os.IsNotExist(err) {

		t.Fatal("canceled acceptance created state")
	}
}
