package protocol

import (
	"strings"
	"time"
)

type WorkerAvailabilityReport struct {
	Accepting bool `json:"accepting"`

	Active int `json:"active"`

	State string `json:"state"`

	Reasons []string `json:"reasons"`

	Updating bool `json:"updating"`

	ChangedAt time.Time `json:"changed_at"`
}

type WorkerPresentationStatus struct {
	Status string `json:"status"`

	Reason string `json:"reason"`

	Reasons []string `json:"reasons,omitempty"`

	Connected bool `json:"connected"`

	Accepting bool `json:"accepting"`

	Active *int `json:"active,omitempty"`
}

func ValidWorkerAvailabilityReason(
	reason string,
) bool {

	switch reason {

	case "manual_pause",
		"manual_gaming",
		"gaming",
		"external_gpu",
		"thermal",
		"battery",
		"schedule",
		"idle_policy",
		"maintenance",
		"shutdown",
		"no_gpu":

		return true
	}

	return false
}

func WorkerAvailabilityReasonLabel(
	reason string,
) string {

	switch reason {

	case "manual_pause":
		return "Manually paused"

	case "manual_gaming":
		return "Manual Gaming Mode"

	case "gaming":
		return "Gaming protection"

	case "external_gpu":
		return "External GPU activity"

	case "thermal":
		return "Thermal protection"

	case "battery":
		return "Battery protection"

	case "schedule":
		return "Outside operating schedule"

	case "idle_policy":
		return "Idle policy"

	case "maintenance":
		return "Maintenance"

	case "shutdown":
		return "Shutdown requested"

	case "no_gpu":
		return "No supported GPU"
	}

	return "Unknown restriction"
}

func ValidWorkerAvailability(
	report *WorkerAvailabilityReport,
) bool {

	if report == nil ||
		report.Active < 0 ||
		report.Active > 65535 ||
		len(report.Reasons) > 16 {

		return false
	}

	switch report.State {

	case "available",
		"computing",
		"paused",
		"protected",
		"draining",
		"releasing",
		"drain_failed",
		"maintenance",
		"stopping",
		"unavailable":

	default:

		return false
	}

	seen := map[string]bool{}

	for _, reason := range report.Reasons {

		if !ValidWorkerAvailabilityReason(reason) ||
			seen[reason] {

			return false
		}

		seen[reason] = true
	}

	if report.Accepting && (len(report.Reasons) != 0 || report.Updating) {

		return false
	}

	if report.Accepting &&
		report.State != "available" &&
		report.State != "computing" {

		return false
	}

	return true
}

// Presentation only. The scheduler must continue
// using the original admission and eligibility rules.
func DescribeWorkerAvailability(
	node Node,
	now time.Time,
	timeout time.Duration,
) WorkerPresentationStatus {

	result := WorkerPresentationStatus{

		Status: "Offline",

		Reason: "No recent heartbeat",
	}

	if node.LastSeen.IsZero() ||
		now.Sub(node.LastSeen) > timeout {

		return result
	}

	result.Connected = true
	result.Accepting = node.Available

	report := node.Availability

	// Backward compatibility with existing Workers.
	if !ValidWorkerAvailability(report) {

		if node.Available {

			result.Status = "Online"

			result.Reason =
				"Available for inference"

		} else {

			result.Status = "Unavailable"

			result.Reason =
				"Restriction reason not reported"
		}

		return result
	}

	active := report.Active

	result.Active = &active

	result.Accepting =
		node.Available && report.Accepting

	reasons := make(map[string]bool)

	for _, reason := range report.Reasons {

		reasons[reason] = true

		result.Reasons = append(
			result.Reasons,
			WorkerAvailabilityReasonLabel(reason),
		)
	}

	switch {

	case reasons["thermal"]:

		result.Status = "Thermal"
		result.Reason = "Thermal protection"

	case report.Updating:

		result.Status = "Updating"
		result.Reason = "Update installation"

	case report.State == "stopping" ||
		reasons["shutdown"]:

		result.Status = "Stopping"
		result.Reason = "Shutdown requested"

	case reasons["manual_pause"]:

		result.Status = "Paused"
		result.Reason = "Manually paused"

	case reasons["manual_gaming"] ||
		reasons["gaming"]:

		result.Status = "Gaming"
		result.Reason = "Gaming protection"

	case reasons["external_gpu"]:

		result.Status = "Protected"
		result.Reason = "External GPU activity"

	case reasons["battery"]:

		result.Status = "Protected"
		result.Reason = "Battery protection"

	case reasons["schedule"]:

		result.Status = "Protected"

		result.Reason =
			"Outside operating schedule"

	case reasons["idle_policy"]:

		result.Status = "Protected"
		result.Reason = "Idle policy"

	case reasons["maintenance"]:

		result.Status = "Maintenance"
		result.Reason = "Maintenance"

	case report.State == "drain_failed":

		result.Status = "Protected"

		result.Reason =
			"Resource cleanup failed"

	case report.State == "draining" ||
		report.State == "releasing":

		result.Status = "Protected"

		result.Reason =
			"Releasing compute resources"

	case reasons["no_gpu"]:

		result.Status = "Unavailable"
		result.Reason = "No supported GPU"

	case active > 0:

		result.Status = "Computing"

		result.Reason =
			"Active compute execution"

	case result.Accepting:

		result.Status = "Online"

		result.Reason =
			"Available for inference"

	default:

		result.Status = "Unavailable"

		result.Reason =
			"Not accepting inference"
	}

	if len(result.Reasons) > 1 {

		result.Reason = strings.Join(
			result.Reasons, " / ",
		)
	}

	return result
}
