package protocol

import "time"

type InstalledRuntimeTelemetry struct {
	ID string `json:"id"`

	Backend string `json:"backend"`

	Version string `json:"version"`

	Ready bool `json:"ready"`

	MeasuredAt time.Time `json:"measured_at"`
}
