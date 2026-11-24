package main

import (
	"ai-cluster/protocol"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestAutomaticProvisioningScheduler(t *testing.T) {
	setupJobTest(t)
	setupRuntimeTestCatalog(t)

	ctx := context.Background()

	cases := []struct {
		name     string
		driver   int
		major    int
		minor    int
		offline  bool
		ready    bool
		expected string
	}{
		{
			"RTX 5070 Ti",
			13050, 12, 0,
			false, false,
			"llama-b12674-cuda13.5-win-amd64",
		},
		{
			"RTX 4070 Laptop",
			13040, 8, 9,
			false, false,
			"llama-b12674-cuda12.4-win-amd64",
		},
		{
			"RTX 3080 Ti",
			12040, 8, 6,
			false, false,
			"llama-b12674-cuda12.4-win-amd64",
		},
		{
			"Unsupported Pascal",
			12040, 6, 1,
			false, false,
			"",
		},
		{
			"Offline GPU",
			13050, 12, 0,
			true, false,
			"",
		},
		{
			"Runtime already ready",
			13050, 12, 0,
			false, true,
			"",
		},
	}

	expected := make(map[string]string)

	for i, tc := range cases {
		id := fmt.Sprintf("%032x", i+1)

		credential := strings.Repeat(
			fmt.Sprintf("%x", i+1),
			64,
		)

		node := insertJobTestNode(
			t,
			id,
			credential,
			fmt.Sprintf("100.64.0.%d", i+1),
		)

		node.Hostname = tc.name
		node.OS = "windows"
		node.Arch = "amd64"

		node.Capabilities.RuntimeProvision = true

		now := time.Now().UTC()

		node.Compute = &protocol.ComputeTelemetry{
			CUDAInitialized: true,
			CUDADriverAPI:   tc.driver,
			MeasuredAt:      now,

			DiskFreeBytes: 100 * 1024 * 1024 * 1024,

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

		if tc.ready {
			node.Compute.RuntimeReady = true
			node.Compute.RuntimeID =
				"llama-b12674-cuda13.5-win-amd64"

			node.Compute.RuntimeVersion = "b12674"
			node.Compute.RuntimeMeasuredAt = &now
		}

		lastSeen := now

		if tc.offline {
			lastSeen = now.Add(-time.Hour)
		}

		raw, err := json.Marshal(node)

		if err != nil {
			t.Fatal(err)
		}

		_, err = db.Exec(`
            UPDATE nodes
            SET payload = ?, last_seen = ?
            WHERE id = ?
        `, string(raw), lastSeen.Unix(), id)

		if err != nil {
			t.Fatal(err)
		}

		if tc.expected != "" {
			expected[id] = tc.expected
		}
	}

	if err := runProvisioningPass(ctx); err != nil {
		t.Fatal(err)
	}

	verifyJobs := func() {
		t.Helper()

		rows, err := db.Query(`
            SELECT worker_id, runtime_id
            FROM jobs
            WHERE type = 'runtime_provision'
            AND status = 'queued'
        `)

		if err != nil {
			t.Fatal(err)
		}

		defer rows.Close()

		seen := make(map[string]bool)

		for rows.Next() {
			var workerID string
			var runtimeID string

			if err := rows.Scan(
				&workerID, &runtimeID,
			); err != nil {
				t.Fatal(err)
			}

			if expected[workerID] != runtimeID {
				t.Fatal(
					"Incorrect provisioning assignment",
					workerID,
					runtimeID,
				)
			}

			if seen[workerID] {
				t.Fatal("Duplicate provisioning job")
			}

			seen[workerID] = true
		}

		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}

		if len(seen) != len(expected) {
			t.Fatalf(
				"Expected %d jobs, got %d",
				len(expected),
				len(seen),
			)
		}
	}

	verifyJobs()

	t.Log("Compatible workers scheduled automatically")
	t.Log("Unsupported workers excluded")
	t.Log("Offline workers excluded")
	t.Log("Already provisioned workers excluded")

	for i := 0; i < 5; i++ {
		if err := runProvisioningPass(ctx); err != nil {
			t.Fatal(err)
		}
	}

	verifyJobs()

	t.Log("Repeated scheduler passes produced no duplicates")
}

func TestProvisioningBackoff(t *testing.T) {
	cases := []struct {
		failures int
		expected time.Duration
	}{
		{0, 0},
		{1, time.Minute},
		{2, 2 * time.Minute},
		{3, 4 * time.Minute},
		{4, 8 * time.Minute},
		{5, 16 * time.Minute},
		{6, 32 * time.Minute},
		{7, time.Hour},
		{100, time.Hour},
	}

	for _, tc := range cases {
		actual := provisioningBackoff(tc.failures)

		if actual != tc.expected {
			t.Fatalf(
				"Failures=%d | expected=%s | got=%s",
				tc.failures,
				tc.expected,
				actual,
			)
		}
	}

	t.Log("Exponential provisioning backoff validated")
}
