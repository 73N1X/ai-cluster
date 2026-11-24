package main

import (
	"ai-cluster/protocol"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestInferenceJobLifecycle(t *testing.T) {
	setupJobTest(t)
	setupRuntimeTestCatalog(t)
	setupModelTestCatalog(t)

	// Synthetic catalog must advertise a valid context limit.
	if masterModelCatalog.Models[0].ContextTokens == 0 {
		masterModelCatalog.Models[0].ContextTokens = 32768
	}

	t.Setenv("CLUSTER_INFERENCE_JOBS", "1")

	model := masterModelCatalog.Models[0]
	ctx := context.Background()

	cases := []struct {
		name      string
		driver    int
		major     int
		minor     int
		memory    uint64
		runtimeID string
	}{
		{
			"RTX 5070 Ti",
			13050, 12, 0,
			17066360832,
			"llama-b12674-cuda13.5-win-amd64",
		},
		{
			"RTX 4070 Laptop",
			13040, 8, 9,
			8585216000,
			"llama-b12674-cuda12.4-win-amd64",
		},
	}

	type pendingInference struct {
		node       protocol.Node
		credential string
		job        protocol.Job
	}

	pending := make([]pendingInference, 0)

	request := protocol.InferenceRequest{
		Prompt:        "Write a thread-safe Go cache.",
		ContextTokens: 2048,
		MaxTokens:     128,
		Temperature:   0.2,
	}

	for i, tc := range cases {
		id := fmt.Sprintf("%032x", i+1)
		credential := strings.Repeat(fmt.Sprintf("%x", i+1), 64)

		node := insertJobTestNode(
			t, id, credential,
			fmt.Sprintf("100.64.0.%d", i+1),
		)

		node.Hostname = tc.name
		node.OS = "windows"
		node.Arch = "amd64"

		node.Capabilities.RuntimeProvision = true
		node.Capabilities.ModelProvision = true
		node.Capabilities.InferenceExecution = true

		now := time.Now().UTC()

		node.Compute = &protocol.ComputeTelemetry{
			CUDAInitialized:   true,
			CUDADriverAPI:     tc.driver,
			MeasuredAt:        now,
			RuntimeReady:      true,
			RuntimeID:         tc.runtimeID,
			RuntimeVersion:    "b12674",
			RuntimeMeasuredAt: &now,
			DiskFreeBytes:     100 * 1024 * 1024 * 1024,
			DiskTotalBytes:    200 * 1024 * 1024 * 1024,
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
			Models: []protocol.InstalledModelTelemetry{
				{
					ModelID:         model.ID,
					Revision:        model.Revision,
					CatalogSequence: masterModelCatalog.Sequence,
					Installed:       true,
					Verified:        true,
					FilesVerified:   len(model.Files),
					TotalBytes:      model.DownloadBytes,
					MeasuredAt:      now,
				},
			},
		}

		payload, err := json.Marshal(node)
		if err != nil {
			t.Fatal(err)
		}

		_, err = db.Exec(
			"UPDATE nodes SET payload = ? WHERE id = ?",
			string(payload), id,
		)
		if err != nil {
			t.Fatal(err)
		}

		body := map[string]any{
			"worker_id": id,
			"model_id":  model.ID,
			"inference": request,
		}

		response := jobTestRequest(
			t, createInferenceJob, credential, body,
		)

		if response.Code != 201 {
			t.Fatal(tc.name, response.Code, response.Body.String())
		}

		var job protocol.Job

		if err := json.Unmarshal(response.Body.Bytes(), &job); err != nil {
			t.Fatal(err)
		}

		if job.Type != protocol.JobInference ||
			job.Status != protocol.JobQueued ||
			job.WorkerID != id ||
			job.ModelID != model.ID {
			t.Fatal("Invalid queued inference job")
		}

		duplicate := jobTestRequest(
			t, createInferenceJob, credential, body,
		)

		if duplicate.Code != 409 {
			t.Fatal("Duplicate active inference accepted")
		}

		pending = append(pending, pendingInference{
			node:       node,
			credential: credential,
			job:        job,
		})

		t.Log(tc.name, "inference queued")
	}

	var queued int

	err := db.QueryRow(`
        SELECT COUNT(*) FROM jobs
        WHERE type = 'inference' AND status = 'queued'
    `).Scan(&queued)

	if err != nil || queued != 2 {
		t.Fatal("Independent worker queues failed", err, queued)
	}

	t.Log("Two independent inference jobs queued")

	for _, item := range pending {
		job, err := dispatchJob(
			ctx, item.node, hashSecret(item.credential),
		)

		if err != nil || job == nil {
			t.Fatal("Inference dispatch failed", err)
		}

		if job.ID != item.job.ID ||
			job.Status != protocol.JobDispatched ||
			!reflect.DeepEqual(job.Inference, &request) {
			t.Fatal("Dispatched inference request mismatch")
		}

		running := protocol.JobResult{
			JobID:  job.ID,
			Status: protocol.JobRunning,
		}

		foreign := jobTestRequest(
			t, submitJobResult,
			strings.Repeat("f", 64), running,
		)

		if foreign.Code != 404 {
			t.Fatal("Foreign worker result accepted")
		}

		response := jobTestRequest(
			t, submitJobResult, item.credential, running,
		)

		if response.Code != 200 {
			t.Fatal("Running state rejected", response.Body.String())
		}

		t.Log(item.node.Hostname, "inference running")
	}

	var runningCount int

	err = db.QueryRow(`
        SELECT COUNT(*) FROM jobs
        WHERE type = 'inference' AND status = 'running'
    `).Scan(&runningCount)

	if err != nil || runningCount != 2 {
		t.Fatal("Concurrent running states failed")
	}

	t.Log("Both workers running independently")

	for _, item := range pending {
		result := protocol.JobResult{
			JobID:  item.job.ID,
			Status: protocol.JobCompleted,
			Inference: &protocol.InferenceResult{
				ModelID:               model.ID,
				RuntimeID:             item.node.Compute.RuntimeID,
				Text:                  "func Add(a, b int) int { return a+b }",
				ContextTokens:         2048,
				PromptTokens:          20,
				GeneratedTokens:       16,
				StartupMS:             2000,
				GenerationMS:          200,
				DurationMS:            2500,
				PromptTokensPerSecond: 1000,
				TokensPerSecond:       80,
				FinishReason:          "stop",
			},
		}

		response := jobTestRequest(
			t, submitJobResult, item.credential, result,
		)

		if response.Code != 200 {
			t.Fatal("Completion rejected", response.Body.String())
		}

		response = jobTestRequest(
			t, submitJobResult, item.credential, result,
		)

		if response.Code != 200 {
			t.Fatal("Idempotent result rejected")
		}

		result.Inference.Text = "Conflicting result"

		response = jobTestRequest(
			t, submitJobResult, item.credential, result,
		)

		if response.Code != 409 {
			t.Fatal("Conflicting terminal result accepted")
		}

		var status string

		err := db.QueryRow(
			"SELECT status FROM jobs WHERE id = ?",
			item.job.ID,
		).Scan(&status)

		if err != nil || status != "completed" {
			t.Fatal("Completion not persisted")
		}

		t.Log(item.node.Hostname, "inference completed")
	}

	t.Log("Remote inference lifecycle verified")
	t.Log("Credential isolation verified")
	t.Log("Concurrent worker assignments verified")
	t.Log("Idempotent completion verified")
}
