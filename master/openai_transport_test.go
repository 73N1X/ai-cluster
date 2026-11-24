package main

import (
	"ai-cluster/protocol"
	"context"
	"strings"
	"testing"
)

func TestOpenAIStreamSessionIsolation(t *testing.T) {
	jobID := strings.Repeat("a", 64)

	session, err := registerInferenceStream(
		jobID, "worker-a",
	)

	if err != nil {
		t.Fatal(err)
	}

	defer unregisterInferenceStream(jobID, session)

	ctx := context.Background()

	delta := protocol.InferenceStreamDelta{
		JobID:    jobID,
		Sequence: 1,
		Content:  "Hello",
	}

	if err := session.accept(
		ctx, "worker-b", delta,
	); err == nil {
		t.Fatal("Unauthorized worker accepted")
	}

	if err := session.accept(
		ctx, "worker-a", delta,
	); err != nil {
		t.Fatal(err)
	}

	if err := session.accept(
		ctx, "worker-a", delta,
	); err == nil {
		t.Fatal("Duplicate sequence accepted")
	}

	delta.Sequence = 3

	if err := session.accept(
		ctx, "worker-a", delta,
	); err == nil {
		t.Fatal("Out-of-order sequence accepted")
	}

	delta.Sequence = 2
	delta.Content = " world"

	if err := session.accept(
		ctx, "worker-a", delta,
	); err != nil {
		t.Fatal(err)
	}

	first := <-session.deltas
	second := <-session.deltas

	if first.Content+second.Content != "Hello world" {
		t.Fatal("Incorrect stream content")
	}

	unregisterInferenceStream(jobID, session)

	delta.Sequence = 3

	if err := session.accept(
		ctx, "worker-a", delta,
	); err == nil {
		t.Fatal("Closed session accepted content")
	}
}

func TestOpenAIStreamBufferLimit(t *testing.T) {
	jobID := strings.Repeat("b", 64)

	session, err := registerInferenceStream(
		jobID, "worker-a",
	)

	if err != nil {
		t.Fatal(err)
	}

	defer unregisterInferenceStream(jobID, session)

	for i := 0; i < inferenceStreamBufferSize; i++ {
		err := session.accept(
			context.Background(),
			"worker-a",
			protocol.InferenceStreamDelta{
				JobID:    jobID,
				Sequence: uint64(i + 1),
				Content:  "a",
			},
		)

		if err != nil {
			t.Fatal(err)
		}
	}

	err = session.accept(
		context.Background(),
		"worker-a",
		protocol.InferenceStreamDelta{
			JobID:    jobID,
			Sequence: uint64(inferenceStreamBufferSize + 1),
			Content:  "a",
		},
	)

	if err == nil {
		t.Fatal("Stream buffer limit not enforced")
	}
}

func TestOpenAIConcurrencyPerKey(t *testing.T) {
	key := "test-key"

	var releases []func()

	defer func() {
		for _, release := range releases {
			release()
		}
	}()

	for i := 0; i < maxOpenAIConcurrentPerKey; i++ {
		release, ok := acquireOpenAIRequest(key)

		if !ok {
			t.Fatal("Request rejected below concurrency limit")
		}

		releases = append(releases, release)
	}

	if release, ok := acquireOpenAIRequest(key); ok {
		release()
		t.Fatal("Per-key concurrency limit exceeded")
	}

	otherRelease, ok := acquireOpenAIRequest("other-key")

	if !ok {
		t.Fatal("Independent API key incorrectly blocked")
	}

	defer otherRelease()

	releases[0]()
	releases[0]()

	release, ok := acquireOpenAIRequest(key)

	if !ok {
		t.Fatal("Concurrency slot was not released")
	}

	defer release()
}

func TestOpenAILegacyWorkerLimits(t *testing.T) {
	request := &protocol.InferenceRequest{
		Prompt:        "Hello",
		ContextTokens: 8192,
		MaxTokens:     512,
	}

	if !protocol.LegacyInferenceLimits(request) {
		t.Fatal("Valid legacy request rejected")
	}

	request.MaxTokens = 513

	if protocol.LegacyInferenceLimits(request) {
		t.Fatal("Extended output assigned to legacy worker")
	}

	request.MaxTokens = 512
	request.ContextTokens = 16384

	if protocol.LegacyInferenceLimits(request) {
		t.Fatal("Extended context assigned to legacy worker")
	}

	request.ContextTokens = 8192
	request.Stream = true

	if protocol.LegacyInferenceLimits(request) {
		t.Fatal("Streaming assigned to legacy worker")
	}
}
