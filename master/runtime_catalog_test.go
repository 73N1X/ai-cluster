package main

import (
	"ai-cluster/protocol"
	"os"
	"testing"
	"time"
)

func TestMasterRuntimeCatalogSelection(t *testing.T) {
	path := os.Getenv(
		"AI_CLUSTER_TEST_MULTI_RUNTIME_CATALOG",
	)

	if path == "" {
		t.Skip("Signed runtime catalog not configured")
	}

	previous := masterRuntimeCatalog

	t.Cleanup(func() {
		masterRuntimeCatalog = previous
	})

	t.Setenv("CLUSTER_RUNTIME_CATALOG", path)
	t.Setenv("CLUSTER_CHANNEL", "dev")

	if err := initMasterRuntimeCatalog(); err != nil {
		t.Fatal(err)
	}

	if masterRuntimeCatalog.Sequence != 2 ||
		len(masterRuntimeCatalog.Runtimes) != 2 {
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
		{
			"Future RTX 3080 Ti",
			12040, 8, 6,
			"llama-b12674-cuda12.4-win-amd64",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			node := &protocol.Node{
				OS:   "windows",
				Arch: "amd64",

				Compute: &protocol.ComputeTelemetry{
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
				},
			}

			selected, err := selectNodeRuntime(node)

			if err != nil {
				t.Fatal(err)
			}

			if selected.ID != tc.expected {
				t.Fatal(
					"Incorrect runtime selected:",
					selected.ID,
				)
			}

			t.Log(
				"Master selected runtime:",
				selected.ID,
			)
		})
	}

	if masterRuntimeDistribution(
		"unknown-runtime",
	) != nil {
		t.Fatal("Unauthorized runtime found")
	}

	t.Log("Dynamic master runtime selection verified")
}
