package main

import (
	"context"
	"testing"
)

func TestBenchmarkCancellationRegistry(t *testing.T) {

	var registry inferenceCancellationRegistry

	parent, parentCancel := context.WithCancel(
		context.Background(),
	)

	defer parentCancel()

	first, firstCancel := context.WithCancel(parent)
	second, secondCancel := context.WithCancel(parent)

	defer firstCancel()
	defer secondCancel()

	firstCleanup, err := registry.Register(
		"first-job",
		firstCancel,
	)

	if err != nil {
		t.Fatal(err)
	}

	defer firstCleanup()

	secondCleanup, err := registry.Register(
		"second-job",
		secondCancel,
	)

	if err != nil {
		t.Fatal(err)
	}

	defer secondCleanup()

	if _, err := registry.Register(
		"first-job",
		firstCancel,
	); err == nil {

		t.Fatal("duplicate registration accepted")
	}

	if registry.Cancel("unknown-job") {
		t.Fatal("unknown job accepted")
	}

	if !registry.Cancel("first-job") {
		t.Fatal("registered cancellation failed")
	}

	if first.Err() != context.Canceled {
		t.Fatal("execution context not cancelled")
	}

	if second.Err() != nil {
		t.Fatal("unrelated execution cancelled")
	}

	if parent.Err() != nil {
		t.Fatal("result delivery context cancelled")
	}

	if !registry.Cancel("first-job") {
		t.Fatal("repeated cancellation failed")
	}

	firstCleanup()

	if registry.Cancel("first-job") {
		t.Fatal("completed registration retained")
	}

	t.Log("Targeted execution cancellation verified")
	t.Log("Unrelated execution protected")
	t.Log("Result delivery context preserved")
	t.Log("Duplicate cancellation safety verified")
	t.Log("Registry cleanup verified")
}

func TestBenchmarkCancellationRegistryReplacement(t *testing.T) {

	var registry inferenceCancellationRegistry

	ctx1, cancel1 := context.WithCancel(
		context.Background(),
	)

	defer cancel1()

	cleanup1, err := registry.Register(
		"job", cancel1,
	)

	if err != nil {
		t.Fatal(err)
	}

	cleanup1()

	ctx2, cancel2 := context.WithCancel(
		context.Background(),
	)

	defer cancel2()

	cleanup2, err := registry.Register(
		"job", cancel2,
	)

	if err != nil {
		t.Fatal(err)
	}

	defer cleanup2()

	// Stale cleanup must not remove a newer registration.
	cleanup1()

	if !registry.Cancel("job") {
		t.Fatal("new registration removed by stale cleanup")
	}

	if ctx2.Err() != context.Canceled {
		t.Fatal("new registration not cancelled")
	}

	if ctx1.Err() != nil {
		t.Fatal("obsolete registration cancelled")
	}
}
