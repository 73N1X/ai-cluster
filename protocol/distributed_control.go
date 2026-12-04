package protocol

const (
	DistributedActionReady   = "ready"
	DistributedActionPoll    = "poll"
	DistributedActionRunning = "running"
	DistributedActionFinish  = "finish"
	DistributedActionStopped = "stopped"
	DistributedActionFailed  = "failed"
)

type DistributedInferenceControl struct {
	JobID  string `json:"job_id"`
	Action string `json:"action"`

	Error string `json:"error,omitempty"`

	Result *JobResult `json:"result,omitempty"`
}

type DistributedInferenceControlResponse struct {
	Status string `json:"status"`
	Stop   bool   `json:"stop"`
}
