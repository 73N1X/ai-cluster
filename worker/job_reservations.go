package main

import (
	"ai-cluster/protocol"
	"strings"
	"sync"
)

type remoteJobReservation struct {
	ResourceID string
	GPUUUID    string
	Backend    string
}

type remoteJobReservations struct {
	mu sync.Mutex

	jobs map[string]remoteJobReservation
}

func (r *remoteJobReservations) Acquire(
	job protocol.Job,
) bool {

	r.mu.Lock()
	defer r.mu.Unlock()

	if job.ID == "" {
		return false
	}

	if isDistributedInferenceJob(job) &&
		!validDistributedInferenceAssignment(
			job, job.WorkerID,
		) {

		return false
	}

	resourceID := job.GPUResourceID

	if job.Inference != nil &&
		(len(job.Inference.ShardGPUUUIDs) != 0 ||
			job.Inference.ShardPlan != nil) {

		if !validShardedInferenceAssignment(job) {
			return false
		}

		// Sharded execution is initially Worker-exclusive.
		// Preserve the physical identity on the job itself.
		resourceID = ""
	}

	if resourceID != "" {

		if !protocol.ValidGPUResourceID(resourceID) ||
			job.Type != protocol.JobInference ||
			job.Inference == nil ||
			job.Inference.BenchmarkProfile != "" ||
			!protocol.ValidInferenceGPUUUID(
				job.Inference.GPUUUID,
			) {

			return false
		}
	}

	if _, exists := r.jobs[job.ID]; exists {
		return false
	}

	if len(r.jobs) >= protocol.MaxGPUResourcesPerWorker {
		return false
	}

	reservation := remoteJobReservation{
		ResourceID: resourceID,
	}

	if job.Inference != nil {

		reservation.GPUUUID =
			strings.ToLower(job.Inference.GPUUUID)

		reservation.Backend =
			effectiveInferenceBackend(
				job.Inference.Backend,
			)
	}

	for _, reserved := range r.jobs {

		if resourceID == "" ||
			reserved.ResourceID == "" ||
			resourceID == reserved.ResourceID {

			return false
		}

		if reservation.Backend == reserved.Backend &&
			reservation.GPUUUID != "" &&
			reservation.GPUUUID == reserved.GPUUUID {

			return false
		}
	}

	if r.jobs == nil {
		r.jobs = make(map[string]remoteJobReservation)
	}

	r.jobs[job.ID] = reservation

	return true
}

func (r *remoteJobReservations) Release(
	jobID string,
) {

	r.mu.Lock()
	defer r.mu.Unlock()

	delete(r.jobs, jobID)
}

func (r *remoteJobReservations) Active() int {

	r.mu.Lock()
	defer r.mu.Unlock()

	return len(r.jobs)
}
