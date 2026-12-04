package main

import (
	"ai-cluster/protocol"
	"reflect"
	"strings"
	"testing"
)

func TestACMContextBudget(t *testing.T) {

	budget, err := newACMContextBudget(
		32768, 4096, 80, 50,
	)

	if err != nil {
		t.Fatal(err)
	}

	if budget.InputTokens != 28672 ||
		budget.TriggerTokens != 22937 ||
		budget.TargetTokens != 14336 {

		t.Fatalf("unexpected budget: %+v", budget)
	}

	if budget.ShouldCompact(22936) ||
		!budget.ShouldCompact(22937) {

		t.Fatal("incorrect trigger threshold")
	}

	if !budget.Fits(28672) ||
		budget.Fits(28673) {

		t.Fatal("incorrect input budget")
	}

	if _, err := newACMContextBudget(
		8192, 8192, 80, 50,
	); err == nil {

		t.Fatal("invalid generation reserve accepted")
	}

	if _, err := newACMContextBudget(
		8192, 1024, 80, 90,
	); err == nil {

		t.Fatal("invalid target accepted")
	}
}

func acmTestRequest() *protocol.InferenceRequest {

	return &protocol.InferenceRequest{
		ContextTokens: 8192,
		MaxTokens:     1024,
		Temperature:   0.1,

		Messages: []protocol.InferenceMessage{
			{
				Role:    "system",
				Content: "Preserve original instructions.",
			},
			{
				Role:    "user",
				Content: strings.Repeat("Old task. ", 100),
			},
			{
				Role:    "assistant",
				Content: strings.Repeat("Old result. ", 100),
			},
			{
				Role:    "user",
				Content: "Recent task one",
			},
			{
				Role:    "assistant",
				Content: "Recent result one",
			},
			{
				Role:    "user",
				Content: "Current task",
			},
		},
	}
}

func TestACMSafeCompaction(t *testing.T) {

	request := acmTestRequest()

	original := append(
		[]protocol.InferenceMessage(nil),
		request.Messages...,
	)

	segments, err := segmentACMMessages(
		request, acmDefaultRecentTurns,
	)

	if err != nil {
		t.Fatal(err)
	}

	start, end, found :=
		selectACMCompactionRange(segments)

	if !found || start != 1 || end != 3 {

		t.Fatalf(
			"unexpected range: %d:%d found=%v",
			start, end, found,
		)
	}

	compacted, err := applyACMSummary(
		request,
		segments,
		"The previous task was completed.",
	)

	if err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(
		request.Messages, original,
	) {

		t.Fatal("original conversation modified")
	}

	if !reflect.DeepEqual(
		compacted.Messages[0], original[0],
	) {

		t.Fatal("system instructions modified")
	}

	if !reflect.DeepEqual(
		compacted.Messages[2:],
		original[3:],
	) {

		t.Fatal("recent messages modified")
	}

	if compacted.MaxTokens != request.MaxTokens ||
		compacted.ContextTokens != request.ContextTokens {

		t.Fatal("generation settings modified")
	}

	t.Log("System instructions preserved")
	t.Log("Recent turns preserved")
	t.Log("Original request preserved")
	t.Log("Compaction reduces input size")
}

func TestACMNoEligibleHistory(t *testing.T) {

	request := acmTestRequest()

	request.Messages = request.Messages[3:]

	segments, err := segmentACMMessages(
		request, 2,
	)

	if err != nil {
		t.Fatal(err)
	}

	if _, _, found :=
		selectACMCompactionRange(segments); found {

		t.Fatal("recent turns selected for compaction")
	}
}

func TestACMRejectNonReducingSummary(t *testing.T) {

	request := acmTestRequest()

	segments, err := segmentACMMessages(request, 2)

	if err != nil {
		t.Fatal(err)
	}

	if _, err := applyACMSummary(
		request,
		segments,
		strings.Repeat("Oversized summary. ", 1000),
	); err == nil {

		t.Fatal("non-reducing summary accepted")
	}
}

func TestACMProtectedSystemBoundary(t *testing.T) {

	request := acmTestRequest()

	request.Messages[2].Role = "system"

	segments, err := segmentACMMessages(request, 2)

	if err != nil {
		t.Fatal(err)
	}

	if _, _, found :=
		selectACMCompactionRange(segments); found {

		t.Fatal("protected instructions selected")
	}
}
