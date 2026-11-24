package main

import (
	"ai-cluster/protocol"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
)

func gpuReservationTestJob(
	id string,
	resourceID string,
) protocol.Job {

	return protocol.Job{
		ID:            id,
		Type:          protocol.JobInference,
		GPUResourceID: resourceID,
		Inference: &protocol.InferenceRequest{
			GPUUUID: "GPU-11111111-1111-1111-1111-111111111111",
		},
	}
}

func TestRemoteGPUReservationExclusivity(t *testing.T) {

	var reservations remoteJobReservations

	first := gpuReservationTestJob(
		"job-a", "pci/0000:01:00.0",
	)

	second := gpuReservationTestJob(
		"job-b", "pci/0000:02:00.0",
	)

	second.Inference.GPUUUID =
		"GPU-22222222-2222-2222-2222-222222222222"

	conflicting := gpuReservationTestJob(
		"job-c", "pci/0000:01:00.0",
	)

	global := gpuReservationTestJob(
		"job-global", "",
	)

	if !reservations.Acquire(first) {
		t.Fatal("First GPU reservation rejected")
	}

	if reservations.Acquire(first) {
		t.Fatal("Duplicate job accepted")
	}

	if !reservations.Acquire(second) {
		t.Fatal("Independent GPU reservation rejected")
	}

	conflicting.Inference.Backend = "Vulkan"

	if reservations.Acquire(conflicting) {
		t.Fatal("Cross-backend GPU conflict accepted")
	}

	if reservations.Acquire(global) {
		t.Fatal("Global job accepted during GPU execution")
	}

	if reservations.Active() != 2 {
		t.Fatal("Incorrect active reservation count")
	}

	reservations.Release(first.ID)

	if !reservations.Acquire(conflicting) {
		t.Fatal("Released GPU could not be reassigned")
	}

	reservations.Release(conflicting.ID)
	reservations.Release(second.ID)

	if !reservations.Acquire(global) {
		t.Fatal("Global job rejected after GPU release")
	}

	if reservations.Acquire(first) {
		t.Fatal("GPU job accepted during global reservation")
	}

	reservations.Release(global.ID)

	if reservations.Active() != 0 {
		t.Fatal("Reservation leak")
	}
}

func TestRemoteGPUReservationRace(t *testing.T) {

	var reservations remoteJobReservations
	var accepted atomic.Int32

	var wg sync.WaitGroup

	for i := 0; i < 64; i++ {

		wg.Add(1)

		go func(index int) {

			defer wg.Done()

			job := gpuReservationTestJob(
				fmt.Sprintf("job-%d", index),
				"pci/0000:01:00.0",
			)

			if reservations.Acquire(job) {
				accepted.Add(1)
			}

		}(i)
	}

	wg.Wait()

	if accepted.Load() != 1 {
		t.Fatalf(
			"Expected one reservation, got %d",
			accepted.Load(),
		)
	}
}

func TestRemoteGPUReservationInvalidIdentity(t *testing.T) {

	var reservations remoteJobReservations

	job := gpuReservationTestJob(
		"job-invalid",
		"uuid-only",
	)

	if reservations.Acquire(job) {
		t.Fatal("Invalid physical resource accepted")
	}

	job.GPUResourceID = "pci/0000:01:00.0"
	job.Type = protocol.JobModelProvision

	if reservations.Acquire(job) {
		t.Fatal("Provisioning received individual GPU reservation")
	}

	job.Type = protocol.JobInference
	job.Inference.GPUUUID = ""

	if reservations.Acquire(job) {
		t.Fatal("Missing GPU UUID accepted")
	}

	job.Inference.GPUUUID =
		"GPU-11111111-1111-1111-1111-111111111111"

	job.Inference.BenchmarkProfile = "basic-v1"

	if reservations.Acquire(job) {
		t.Fatal("Benchmark received concurrent reservation")
	}
}

func TestRemoteGPUReservationDuplicateBackendUUID(t *testing.T) {

	var reservations remoteJobReservations

	first := gpuReservationTestJob(
		"job-a",
		"pci/0000:01:00.0",
	)

	second := gpuReservationTestJob(
		"job-b",
		"pci/0000:02:00.0",
	)

	if !reservations.Acquire(first) {
		t.Fatal("Initial GPU reservation rejected")
	}

	if reservations.Acquire(second) {
		t.Fatal("Same backend UUID reserved twice")
	}

	second.Inference.GPUUUID =
		"GPU-22222222-2222-2222-2222-222222222222"

	if !reservations.Acquire(second) {
		t.Fatal("Independent GPU reservation rejected")
	}
}

func TestRemoteGPUReservationExpirationIsolation(t *testing.T) {

	var reservations remoteJobReservations

	original := gpuReservationTestJob(
		"original-job",
		"pci/0000:01:00.0",
	)

	replacement := gpuReservationTestJob(
		"replacement-job",
		"pci/0000:01:00.0",
	)

	independent := gpuReservationTestJob(
		"independent-job",
		"pci/0000:02:00.0",
	)

	independent.Inference.GPUUUID =
		"GPU-22222222-2222-2222-2222-222222222222"

	if !reservations.Acquire(original) {
		t.Fatal("Initial reservation rejected")
	}

	// Simulate reassignment by the Master while local
	// execution has not yet released the original job.

	if reservations.Acquire(replacement) {
		t.Fatal("GPU reassigned before local execution released")
	}

	if !reservations.Acquire(independent) {
		t.Fatal("Independent GPU incorrectly blocked")
	}

	reservations.Release(original.ID)

	if !reservations.Acquire(replacement) {
		t.Fatal("GPU unavailable after local release")
	}

	reservations.Release(replacement.ID)
	reservations.Release(independent.ID)

	if reservations.Active() != 0 {
		t.Fatal("Local GPU reservation leak")
	}
}
