package protocol

import "time"

type JobType string
type JobStatus string

const (
	JobBenchmark JobType = "benchmark_tcp"
)

const (
	JobQueued     JobStatus = "queued"
	JobDispatched JobStatus = "dispatched"
	JobRunning    JobStatus = "running"
	JobCompleted  JobStatus = "completed"
	JobFailed     JobStatus = "failed"
	JobExpired    JobStatus = "expired"
)

type Job struct {
	ID           string    `json:"id"`
	Type         JobType   `json:"type"`
	Status       JobStatus `json:"status"`
	WorkerID     string    `json:"worker_id"`
	TargetNodeID string    `json:"target_node_id"`

	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

type JobResult struct {
	JobID      string                 `json:"job_id"`
	Status     JobStatus              `json:"status"`
	Throughput *ThroughputMeasurement `json:"throughput,omitempty"`
	Error      string                 `json:"error,omitempty"`
}

type HeartbeatResponse struct {
	Status string `json:"status"`
	Job    *Job   `json:"job,omitempty"`
}
