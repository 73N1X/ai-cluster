package main

import (
	"ai-cluster/protocol"
	"testing"
)

const authorizedRuntimeID = "llama-b12674-cuda13.5-win-amd64"

const authorizedRuntimeCatalogSequence uint64 = 1

func setupRuntimeTestCatalog(t *testing.T) {
	t.Helper()

	previous := masterRuntimeCatalog

	t.Cleanup(func() {
		masterRuntimeCatalog = previous
	})

	masterRuntimeCatalog = &protocol.RuntimeCatalog{
		Schema:   1,
		Kind:     "runtime_catalog",
		Sequence: 1,
		Channel:  "dev",

		Runtimes: []protocol.RuntimeDistribution{
			{
				ID:      authorizedRuntimeID,
				Version: "b12674",
				Engine:  "llama.cpp",
				OS:      "windows",
				Arch:    "amd64",
				Backend: "CUDA",

				CUDAToolkit:      13050,
				MinCUDADriverAPI: 13050,
				MinComputeMajor:  8,

				DownloadBytes:     652126608,
				InstalledBytes:    837235309,
				RequiredDiskBytes: 2026232829,
			},
			{
				ID:      "llama-b12674-cuda12.4-win-amd64",
				Version: "b12674",
				Engine:  "llama.cpp",
				OS:      "windows",
				Arch:    "amd64",
				Backend: "CUDA",

				CUDAToolkit:      12040,
				MinCUDADriverAPI: 12040,
				MinComputeMajor:  8,

				DownloadBytes:     749575319,
				InstalledBytes:    1407955229,
				RequiredDiskBytes: 2694401460,
			},
		},
	}
}
