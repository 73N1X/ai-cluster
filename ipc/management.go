package ipc

import "time"

const (
	MethodGetAvailability  = "ipc.getAvailability"
	MethodPauseWorker      = "ipc.pauseWorker"
	MethodResumeWorker     = "ipc.resumeWorker"
	MethodSetGamingMode    = "ipc.setGamingMode"
	MethodCancelActiveJobs = "ipc.cancelActiveJobs"
	MethodStopWorker       = "ipc.stopWorker"
)

type AvailabilityBlock struct {
	Reason string    `json:"reason"`
	Since  time.Time `json:"since"`
}

type AvailabilityStatus struct {
	Accepting bool   `json:"accepting"`
	State     string `json:"state"`

	Active int `json:"active"`

	Blocks []AvailabilityBlock `json:"blocks"`

	ChangedAt time.Time `json:"changed_at"`

	DrainPending bool   `json:"drain_pending"`
	DrainError   string `json:"drain_error,omitempty"`

	DrainCompletedAt *time.Time `json:"drain_completed_at,omitempty"`
}

type GamingModeRequest struct {
	Enabled bool `json:"enabled"`
}

type ManagementResult struct {
	Accepted bool `json:"accepted"`

	CancelledExecutions int `json:"cancelled_executions"`

	Availability AvailabilityStatus `json:"availability"`
}

func IsManagementMethod(method string) bool {
	switch method {
	case MethodGetAvailability,
		MethodPauseWorker,
		MethodResumeWorker,
		MethodSetGamingMode,
		MethodCancelActiveJobs, MethodStopWorker:

		return true

	default:
		return false
	}
}
