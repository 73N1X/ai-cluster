package protocol

import (
	"testing"
	"time"
)

func TestAutomaticRuntimeSelection(t *testing.T) {

	catalog := &RuntimeCatalog{
		Runtimes: []RuntimeDistribution{
			{
				ID:      "cuda13.5",
				OS:      "windows",
				Arch:    "amd64",
				Backend: "CUDA",

				CUDAToolkit:      13050,
				MinCUDADriverAPI: 13050,
				MinComputeMajor:  8,

				RequiredDiskBytes: 2026232829,
				DownloadBytes:     652126608,
			},
			{
				ID:      "cuda12.4",
				OS:      "windows",
				Arch:    "amd64",
				Backend: "CUDA",

				CUDAToolkit:      12040,
				MinCUDADriverAPI: 12040,
				MinComputeMajor:  8,

				RequiredDiskBytes: 2694401460,
				DownloadBytes:     749575319,
			},
		},
	}

	cases := []struct {
		name     string
		driver   int
		major    int
		minor    int
		expected string
	}{
		{
			"RTX 5070 Ti",
			13050, 12, 0,
			"cuda13.5",
		},
		{
			"RTX 4070 Laptop",
			13040, 8, 9,
			"cuda12.4",
		},
		{
			"RTX 3080 Ti",
			12040, 8, 6,
			"cuda12.4",
		},
		{
			"RTX 3090 updated driver",
			13050, 8, 6,
			"cuda13.5",
		},
		{
			"RTX 4060",
			12080, 8, 9,
			"cuda12.4",
		},
		{
			"Blackwell insufficient driver",
			13040, 12, 0,
			"",
		},
		{
			"Pascal unsupported",
			12040, 6, 1,
			"",
		},
		{
			"Insufficient CUDA driver",
			12000, 8, 6,
			"",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {

			compute := &ComputeTelemetry{
				CUDAInitialized: true,
				CUDADriverAPI:   tc.driver,

				MeasuredAt: time.Now().UTC(),

				DiskFreeBytes: 100 * 1024 * 1024 * 1024,

				DiskTotalBytes: 200 * 1024 * 1024 * 1024,

				CUDADevices: []CUDADevice{
					{
						ComputeMajor: tc.major,
						ComputeMinor: tc.minor,
					},
				},
			}

			selected, err := SelectRuntime(
				catalog,
				compute,
				"windows",
				"amd64",
				"",
			)

			if tc.expected == "" {

				if err == nil {
					t.Fatal(
						"Unsupported runtime selected",
					)
				}

				t.Log("No compatible runtime")
				return
			}

			if err != nil ||
				selected == nil {
				t.Fatal(err)
			}

			if selected.ID != tc.expected {
				t.Fatalf(
					"Expected %s, got %s",
					tc.expected,
					selected.ID,
				)
			}

			t.Log("Selected:", selected.ID)
		})
	}
}
