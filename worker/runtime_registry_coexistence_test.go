package main

import (
	"context"
	"os"
	"testing"
)

func TestRuntimeRegistryCoexistenceReal(t *testing.T) {

	path := os.Getenv(
		"AI_CLUSTER_TEST_MULTI_RUNTIME_CATALOG",
	)

	if path == "" {
		t.Skip("Signed runtime catalog not configured")
	}

	data, err := os.ReadFile(path)

	if err != nil {
		t.Fatal(err)
	}

	catalog, err := verifyRuntimeCatalog(data)

	if err != nil {
		t.Fatal(err)
	}

	if len(catalog.Runtimes) < 2 {
		t.Fatal("Multiple runtime distributions required")
	}

	first := catalog.Runtimes[0].ID
	second := catalog.Runtimes[1].ID

	directory := t.TempDir()
	ctx := context.Background()

	if err := persistRuntimeRegistry(
		ctx, directory, data, first,
	); err != nil {
		t.Fatal(err)
	}

	if err := persistRuntimeRegistry(
		ctx, directory, data, second,
	); err != nil {
		t.Fatal(err)
	}

	registry, err := readRuntimeRegistry(directory)

	if err != nil {
		t.Fatal(err)
	}

	if len(registry.InstalledRuntimeIDs) != 2 {
		t.Fatalf(
			"Expected two installations, got %v",
			registry.InstalledRuntimeIDs,
		)
	}

	for _, id := range []string{first, second} {

		distribution, location, err :=
			loadInstalledRuntimeRegistry(
				ctx,
				directory,
				id,
			)

		if err != nil {
			t.Fatal(err)
		}

		if distribution.ID != id {
			t.Fatal("Incorrect runtime resolved")
		}

		t.Log("Restored:", distribution.ID)
		t.Log("Directory:", location)
	}

	active, _, err := loadRuntimeRegistry(
		ctx,
		directory,
	)

	if err != nil {
		t.Fatal(err)
	}

	if active.ID != second {
		t.Fatal("Active runtime compatibility lost")
	}

	_, _, err = loadInstalledRuntimeRegistry(
		ctx,
		directory,
		"unauthorized-runtime",
	)

	if err == nil {
		t.Fatal("Unauthorized runtime accepted")
	}

	t.Log("Multiple runtime registrations validated")
}
