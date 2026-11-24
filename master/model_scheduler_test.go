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

func TestAutomaticModelScheduler(t *testing.T) {
	setupJobTest(t)
	setupRuntimeTestCatalog(t)
	setupModelTestCatalog(t)

	modelID := masterModelCatalog.Models[0].ID

	t.Setenv("CLUSTER_AUTO_MODEL", modelID)

	ctx := context.Background()

	cases := []struct {
		name      string
		driver    int
		major     int
		minor     int
		memory    uint64
		runtimeID string
		installed bool
		expected  bool
	}{
		{
			"RTX 5070 Ti",
			13050, 12, 0,
			17066360832,
			"llama-b12674-cuda13.5-win-amd64",
			false, true,
		},
		{
			"RTX 4070 Laptop",
			13040, 8, 9,
			8585216000,
			"llama-b12674-cuda12.4-win-amd64",
			false, true,
		},
		{
			"Insufficient VRAM",
			13040, 8, 6,
			4 * 1024 * 1024 * 1024,
			"llama-b12674-cuda12.4-win-amd64",
			false, false,
		},
		{
			"Model already verified",
			13050, 12, 0,
			17066360832,
			"llama-b12674-cuda13.5-win-amd64",
			true, false,
		},
	}

	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {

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
			node.Capabilities.ModelProvision = true

			now := time.Now().UTC()

			node.Compute = &protocol.ComputeTelemetry{
				CUDAInitialized: true,
				CUDADriverAPI:   tc.driver,
				MeasuredAt:      now,

				RuntimeReady:      true,
				RuntimeID:         tc.runtimeID,
				RuntimeVersion:    "b12674",
				RuntimeMeasuredAt: &now,

				DiskFreeBytes: 100 * 1024 * 1024 * 1024,

				DiskTotalBytes: 200 * 1024 * 1024 * 1024,

				CUDADevices: []protocol.CUDADevice{
					{
						Index:        0,
						Name:         tc.name,
						UUID:         "GPU-12345678-1234-1234-1234-123456789abc",
						ComputeMajor: tc.major,
						ComputeMinor: tc.minor,
						MemoryBytes:  tc.memory,
					},
				},
			}

			if tc.installed {
				model := masterModelCatalog.Models[0]

				node.Compute.Models =
					[]protocol.InstalledModelTelemetry{
						{
							ModelID:         model.ID,
							Revision:        model.Revision,
							CatalogSequence: masterModelCatalog.Sequence,

							Installed:     true,
							Verified:      true,
							FilesVerified: len(model.Files),
							TotalBytes:    model.DownloadBytes,
							MeasuredAt:    now,
						},
					}
			}

			payload, err := json.Marshal(node)

			if err != nil {
				t.Fatal(err)
			}

			_, err = db.Exec(`
                UPDATE nodes
                SET payload = ?
                WHERE id = ?
            `, string(payload), id)

			if err != nil {
				t.Fatal(err)
			}

			job, err := scheduleModelProvision(
				ctx, id,
			)

			if err != nil {
				t.Fatal(err)
			}

			if !tc.expected {
				if job != nil {
					t.Fatal("Unexpected model assignment")
				}

				t.Log("Worker correctly excluded")
				return
			}

			if job == nil ||
				job.Type != protocol.JobModelProvision ||
				job.ModelID != modelID ||
				job.RuntimeID != "" ||
				job.TargetNodeID != id {
				t.Fatal("Invalid model assignment")
			}

			duplicate, err := scheduleModelProvision(
				ctx, id,
			)

			if err != nil || duplicate != nil {
				t.Fatal("Duplicate model job")
			}

			dispatched, err := dispatchJob(
				ctx,
				node,
				hashSecret(credential),
			)

			if err != nil ||
				dispatched == nil ||
				dispatched.ID != job.ID {
				t.Fatal("Model dispatch failed", err)
			}

			running := protocol.JobResult{
				JobID:  job.ID,
				Status: protocol.JobRunning,
			}

			response := jobTestRequest(
				t,
				submitJobResult,
				credential,
				running,
			)

			if response.Code != 200 {
				t.Fatal(
					"Running state rejected:",
					response.Body.String(),
				)
			}

			result := protocol.JobResult{
				JobID:  job.ID,
				Status: protocol.JobCompleted,

				Model: &protocol.ModelProvisionResult{
					ModelID:         modelID,
					CatalogSequence: masterModelCatalog.Sequence,

					Installed:     true,
					Verified:      true,
					FilesVerified: 1,
					TotalBytes:    4683073536,
					DurationMS:    300000,
				},
			}

			response = jobTestRequest(
				t,
				submitJobResult,
				credential,
				result,
			)

			if response.Code != 200 {
				t.Fatal(
					"Model completion rejected:",
					response.Body.String(),
				)
			}

			retry, err := scheduleModelProvision(
				ctx, id,
			)

			if err != nil || retry != nil {
				t.Fatal("Premature model retry")
			}

			t.Log("Model assigned automatically")
			t.Log("Model job dispatched")
			t.Log("Model completion accepted")
			t.Log("Duplicate and premature retry prevented")
		})
	}
}
