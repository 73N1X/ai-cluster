package main

import (
	"ai-cluster/protocol"
	"context"
	"os"
	"testing"
	"time"
)

func TestMultiRuntimeCatalogReal(t *testing.T) {
	path := os.Getenv(
		"AI_CLUSTER_TEST_MULTI_RUNTIME_CATALOG",
	)

	if path == "" {
		t.Skip("Multi-runtime catalog not configured")
	}

	data, err := os.ReadFile(path)

	if err != nil {
		t.Fatal(err)
	}

	catalog, err := verifyRuntimeCatalog(data)

	if err != nil {
		t.Fatal(err)
	}

	if catalog.Sequence != 2 ||
		len(catalog.Runtimes) != 2 {
		t.Fatal("Unexpected runtime catalog")
	}

	cases := []struct {
		name     string
		driver   int
		major    int
		minor    int
		expected string
	}{
		{
			"BOURNE2",
			13050, 12, 0,
			"llama-b12674-cuda13.5-win-amd64",
		},
		{
			"DESKTOP-EP96AU1",
			13040, 8, 9,
			"llama-b12674-cuda12.4-win-amd64",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {

			compute := &protocol.ComputeTelemetry{
				CUDAInitialized: true,
				CUDADriverAPI:   tc.driver,
				MeasuredAt:      time.Now().UTC(),

				DiskFreeBytes: 100 * 1024 * 1024 * 1024,

				DiskTotalBytes: 200 * 1024 * 1024 * 1024,

				CUDADevices: []protocol.CUDADevice{
					{
						ComputeMajor: tc.major,
						ComputeMinor: tc.minor,
					},
				},
			}

			selected, err := protocol.SelectRuntime(
				catalog,
				compute,
				"windows",
				"amd64",
				"",
			)

			if err != nil {
				t.Fatal(err)
			}

			if selected.ID != tc.expected {
				t.Fatal(
					"Incorrect runtime selected:",
					selected.ID,
				)
			}

			directory := t.TempDir()

			ctx := context.Background()

			if err := persistRuntimeRegistry(
				ctx,
				directory,
				data,
				selected.ID,
			); err != nil {
				t.Fatal(err)
			}

			restored, location, err :=
				loadRuntimeRegistry(
					ctx,
					directory,
				)

			if err != nil {
				t.Fatal(err)
			}

			if restored.ID != selected.ID {
				t.Fatal(
					"Incorrect runtime restored",
				)
			}

			t.Log("Selected:", selected.ID)
			t.Log("Registry persisted and restored")
			t.Log("Runtime directory:", location)
		})
	}

	t.Log("Signed multi-runtime catalog validated")
}
