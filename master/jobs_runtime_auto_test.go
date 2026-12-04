package main

import (
	"ai-cluster/protocol"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestAutomaticRuntimeJob(t *testing.T) {
	setupJobTest(t)
	setupRuntimeTestCatalog(t)

	cases := []struct {
		name     string
		id       string
		token    string
		driver   int
		major    int
		minor    int
		expected string
	}{
		{
			"RTX 5070 Ti",
			strings.Repeat("a", 32),
			strings.Repeat("b", 64),
			13050, 12, 0,
			"llama-b12674-cuda13.5-win-amd64",
		},
		{
			"RTX 4070 Laptop",
			strings.Repeat("c", 32),
			strings.Repeat("d", 64),
			13040, 8, 9,
			"llama-b12674-cuda12.4-win-amd64",
		},
		{
			"RTX 3080 Ti",
			strings.Repeat("e", 32),
			strings.Repeat("f", 64),
			12040, 8, 6,
			"llama-b12674-cuda12.4-win-amd64",
		},
		{
			"Unsupported GPU",
			strings.Repeat("1", 32),
			strings.Repeat("2", 64),
			12040, 6, 1,
			"",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			node := insertJobTestNode(
				t,
				tc.id,
				tc.token,
				"100.64.0.1",
			)

			node.OS = "windows"
			node.Arch = "amd64"
			node.Capabilities.RuntimeProvision = true

			node.Compute = &protocol.ComputeTelemetry{
				CUDAInitialized: true,
				CUDADriverAPI:   tc.driver,
				MeasuredAt:      time.Now().UTC(),

				DiskFreeBytes:  100 * 1024 * 1024 * 1024,
				DiskTotalBytes: 200 * 1024 * 1024 * 1024,

				CUDADevices: []protocol.CUDADevice{
					{
						Index:        0,
						Name:         tc.name,
						UUID:         "GPU-12345678-1234-1234-1234-123456789abc",
						ComputeMajor: tc.major,
						ComputeMinor: tc.minor,
						MemoryBytes:  8 * 1024 * 1024 * 1024,
					},
				},
			}

			raw, err := json.Marshal(node)

			if err != nil {
				t.Fatal(err)
			}

			_, err = db.Exec(
				"UPDATE nodes SET payload = ? WHERE id = ?",
				string(raw),
				tc.id,
			)

			if err != nil {
				t.Fatal(err)
			}

			response := jobTestRequest(
				t,
				createRuntimeJob,
				"",
				map[string]any{
					"worker_id":        tc.id,
					"catalog_sequence": masterRuntimeCatalog.Sequence,
				},
			)

			if tc.expected == "" {
				if response.Code != 409 {
					t.Fatal("Unsupported worker accepted")
				}

				return
			}

			if response.Code != 201 {
				t.Fatalf(
					"Job creation failed: %d %s",
					response.Code,
					response.Body.String(),
				)
			}

			var job protocol.Job

			if err := json.Unmarshal(
				response.Body.Bytes(),
				&job,
			); err != nil {
				t.Fatal(err)
			}

			if job.RuntimeID != tc.expected {
				t.Fatal(
					"Incorrect runtime selected:",
					job.RuntimeID,
				)
			}

			delivered, err := dispatchJob(
				context.Background(),
				node,
				hashSecret(tc.token),
			)

			if err != nil ||
				delivered == nil ||
				delivered.ID != job.ID {
				t.Fatal("Automatic runtime dispatch failed", err)
			}

			t.Log("Automatically selected:", job.RuntimeID)
			t.Log("Runtime job dispatched successfully")
		})
	}
}
