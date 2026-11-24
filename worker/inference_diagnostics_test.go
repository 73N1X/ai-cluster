package main

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestInferenceDelayedOffload(t *testing.T) {
	output := newInferenceOutputBuffer(4096)

	ctx, cancel := context.WithTimeout(
		context.Background(),
		2*time.Second,
	)
	defer cancel()

	done := make(chan struct{})

	go func() {
		time.Sleep(200 * time.Millisecond)

		output.Write([]byte(
			"load_tensors: offloaded 29/29 layers to GPU\n" +
				"load_tensors: CUDA0 model buffer size = 4350.50 MiB\n",
		))
	}()

	if err := waitInferenceOffload(
		ctx, output, done,
	); err != nil {
		t.Fatal(err)
	}

	t.Log("Delayed GPU evidence accepted")
}

func TestInferenceMissingOffloadDiagnostics(t *testing.T) {
	output := newInferenceOutputBuffer(4096)

	ctx, cancel := context.WithTimeout(
		context.Background(),
		200*time.Millisecond,
	)
	defer cancel()

	err := waitInferenceOffload(
		ctx, output, make(chan struct{}),
	)

	if err == nil {
		t.Fatal("Missing GPU evidence accepted")
	}

	if !strings.Contains(err.Error(), "log_bytes=0") {
		t.Fatal("Missing diagnostic information", err)
	}

	t.Log(err)
}

func TestInferenceDiagnosticPrivacy(t *testing.T) {
	output := newInferenceOutputBuffer(4096)

	secret := strings.Repeat("a", 64)

	output.Write([]byte(
		"CUDA initialized\nAPI key: " + secret,
	))

	diagnostics := inferenceOffloadDiagnostics(output)

	if strings.Contains(diagnostics, secret) {
		t.Fatal("Secret leaked in diagnostics")
	}

	if !strings.Contains(diagnostics, "cuda=true") {
		t.Fatal("CUDA evidence missing")
	}

	t.Log("Diagnostic privacy verified")
}

func TestInferenceOffloadProcessExit(t *testing.T) {
	output := newInferenceOutputBuffer(4096)

	done := make(chan struct{})
	close(done)

	err := waitInferenceOffload(
		context.Background(), output, done,
	)

	if err == nil {
		t.Fatal("Exited process accepted")
	}

	t.Log("Premature process exit rejected")
}
