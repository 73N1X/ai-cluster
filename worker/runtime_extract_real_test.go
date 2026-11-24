package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRuntimeExtractReal(t *testing.T) {
	source := os.Getenv(
		"AI_CLUSTER_TEST_RUNTIME_SOURCE",
	)

	if source == "" {
		t.Skip("Real runtime source not configured")
	}

	data, err := os.ReadFile(
		filepath.Join(
			source,
			"catalog.signed.json",
		),
	)

	if err != nil {
		t.Fatal(err)
	}

	catalog, err := verifyRuntimeCatalog(data)

	if err != nil {
		t.Fatal(err)
	}

	distribution := &catalog.Runtimes[0]

	destination := t.TempDir()

	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Minute,
	)

	defer cancel()

	started := time.Now()

	count := 0

	for _, p := range distribution.Packages {
		t.Logf(
			"Extracting %s",
			p.Filename,
		)

		if err := extractRuntimePackage(
			ctx,
			filepath.Join(source, p.Filename),
			destination,
			p,
		); err != nil {
			t.Fatal(err)
		}

		count += len(p.Files)
	}

	if err := verifyInstalledRuntime(
		ctx,
		destination,
		distribution,
	); err != nil {
		t.Fatal(err)
	}

	t.Logf(
		"Verified %d files | %.2f MiB | Elapsed: %s",
		count,
		float64(distribution.InstalledBytes)/1048576,
		time.Since(started),
	)
}
