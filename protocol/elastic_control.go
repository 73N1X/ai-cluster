package protocol

import "fmt"

const (
	ElasticControlPoll    = "poll"
	ElasticControlReady   = "ready"
	ElasticControlRunning = "running"
	ElasticControlFailed  = "failed"
	ElasticControlStopped = "stopped"
	ElasticControlFinish  = "finish"
)

type ElasticControlRequest struct {
	Version    int        `json:"version"`
	JobID      string     `json:"job_id"`
	PlanSHA256 string     `json:"plan_sha256"`
	Action     string     `json:"action"`
	Result     *JobResult `json:"result,omitempty"`
}

type ElasticControlResponse struct {
	Version        int    `json:"version"`
	Status         string `json:"status"`
	Stop           bool   `json:"stop"`
	Finalized      bool   `json:"finalized"`
	ResultAccepted bool   `json:"result_accepted,omitempty"`
}

func ValidateElasticControlRequest(
	request *ElasticControlRequest,
) error {

	if request == nil ||
		request.Version != ElasticComputeProtocolVersion ||
		!ValidDistributedInferenceToken(request.JobID) ||
		!ValidDistributedInferenceToken(request.PlanSHA256) {

		return fmt.Errorf("invalid elastic control identity")
	}

	if request.Action == ElasticControlFinish {

		if request.Result == nil ||
			request.Result.JobID != request.JobID ||
			request.Result.Status != JobCompleted ||
			request.Result.Inference == nil {

			return fmt.Errorf("invalid elastic finish result")
		}

		return nil
	}

	if request.Result != nil {
		return fmt.Errorf("unexpected elastic control result")
	}

	switch request.Action {

	case ElasticControlPoll,
		ElasticControlReady,
		ElasticControlRunning,
		ElasticControlFailed,
		ElasticControlStopped:

		return nil

	default:

		return fmt.Errorf("unknown elastic control action")
	}
}
