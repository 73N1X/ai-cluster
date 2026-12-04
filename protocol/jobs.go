package protocol

import "time"

type JobType string
type JobStatus string

const (
	JobElasticInference      JobType = "elastic_inference"
	JobElasticRPCParticipant JobType = "elastic_rpc_participant"
)

const (
	JobBenchmark            JobType = "benchmark_tcp"
	JobRuntimeProvision     JobType = "runtime_provision"
	JobModelProvision       JobType = "model_provision"
	JobInference            JobType = "inference"
	JobDistributedInference JobType = "distributed_inference"
	JobRPCParticipant       JobType = "rpc_participant"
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
	Elastic *ElasticWorkerAssignment `json:"elastic,omitempty"`

	Distributed *DistributedInferenceAssignment `json:"distributed,omitempty"`

	GPUResourceID string `json:"gpu_resource_id,omitempty"`

	Inference       *InferenceRequest `json:"inference,omitempty"`
	ModelID         string            `json:"model_id,omitempty"`
	RuntimeID       string            `json:"runtime_id,omitempty"`
	CatalogSequence uint64            `json:"catalog_sequence,omitempty"`
	ID              string            `json:"id"`
	Type            JobType           `json:"type"`
	Status          JobStatus         `json:"status"`
	WorkerID        string            `json:"worker_id"`
	TargetNodeID    string            `json:"target_node_id"`

	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

type JobResult struct {
	Inference  *InferenceResult        `json:"inference,omitempty"`
	Model      *ModelProvisionResult   `json:"model,omitempty"`
	Runtime    *RuntimeProvisionResult `json:"runtime,omitempty"`
	JobID      string                  `json:"job_id"`
	Status     JobStatus               `json:"status"`
	Throughput *ThroughputMeasurement  `json:"throughput,omitempty"`
	Error      string                  `json:"error,omitempty"`
}

type HeartbeatResponse struct {
	Status string `json:"status"`
	Job    *Job   `json:"job,omitempty"`
}
