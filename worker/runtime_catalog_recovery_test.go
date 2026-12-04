package main

import (
	"context"
	"os"
	"testing"
)

func TestRuntimeCatalogRecoveryReal(t *testing.T) {

	oldPath := os.Getenv(
		"AI_CLUSTER_TEST_MULTI_RUNTIME_CATALOG",
	)

	newPath := os.Getenv(
		"AI_CLUSTER_TEST_VULKAN_CATALOG",
	)

	if oldPath == "" || newPath == "" {
		t.Skip("Signed test catalogs not configured")
	}

	oldData, err := os.ReadFile(oldPath)

	if err != nil {
		t.Fatal(err)
	}

	newData, err := os.ReadFile(newPath)

	if err != nil {
		t.Fatal(err)
	}

	oldCatalog, err := verifyRuntimeCatalog(oldData)

	if err != nil {
		t.Fatal(err)
	}

	newCatalog, err := verifyRuntimeCatalog(newData)

	if err != nil {
		t.Fatal(err)
	}

	if oldCatalog.Sequence != 2 ||
		newCatalog.Sequence != 3 {

		t.Fatal("Unexpected catalog sequences")
	}

	const cudaID = "llama-b12674-cuda12.4-win-amd64"
	const vulkanID = "llama-b12674-vulkan-win-amd64"

	ctx := context.Background()
	directory := t.TempDir()

	if err := persistRuntimeRegistry(
		ctx,
		directory,
		oldData,
		cudaID,
	); err != nil {
		t.Fatal(err)
	}

	t.Log("CUDA registered with catalog sequence 2")

	if err := acceptRuntimeCatalog(
		ctx,
		newData,
		directory,
	); err != nil {
		t.Fatal(err)
	}

	t.Log("Catalog sequence 3 accepted")

	// Simulate failed Vulkan installation.
	// Do not persist a new installation registry.

	if err := acceptRuntimeCatalog(
		ctx,
		oldData,
		directory,
	); err == nil {

		t.Fatal("Catalog rollback was accepted")
	}

	t.Log("Old catalog rollback correctly rejected")

	recovered, _, err := loadRuntimeRegistry(
		ctx,
		directory,
	)

	if err != nil {
		t.Fatal("CUDA recovery failed:", err)
	}

	if recovered.ID != cudaID {
		t.Fatal("Incorrect recovered runtime")
	}

	t.Log("CUDA authorization recovered under catalog 3")

	if _, _, err := loadInstalledRuntimeRegistry(
		ctx,
		directory,
		vulkanID,
	); err == nil {

		t.Fatal("Uninstalled Vulkan runtime accepted")
	}

	t.Log("Uninstalled Vulkan runtime correctly rejected")

	if err := persistRuntimeRegistry(
		ctx,
		directory,
		newData,
		vulkanID,
	); err != nil {
		t.Fatal(err)
	}

	for _, id := range []string{
		cudaID,
		vulkanID,
	} {

		distribution, _, err :=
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

		t.Log("Registered runtime resolved:", id)
	}

	active, _, err := loadRuntimeRegistry(
		ctx,
		directory,
	)

	if err != nil {
		t.Fatal(err)
	}

	if active.ID != cudaID {
		t.Fatal("Vulkan installation replaced active CUDA")
	}

	t.Log("Existing CUDA active runtime preserved")

	t.Log("CATALOG RECOVERY AND COEXISTENCE PASS")
}
