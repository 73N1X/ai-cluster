package ipc

import "ai-cluster/telemetry/identity"

type MonitorObservation struct {
	ID         string  `json:"id"`
	Unit       string  `json:"unit"`
	Value      float64 `json:"value"`
	Source     string  `json:"source"`
	MeasuredAt string  `json:"measured_at"`
}

type MonitorSensor struct {
	ID         string               `json:"id"`
	Selected   MonitorObservation   `json:"selected"`
	Candidates []MonitorObservation `json:"candidates"`
}

type GPUMonitorSnapshot struct {
	Identity   identity.Binding `json:"identity"`
	MeasuredAt string           `json:"measured_at"`
	Sources    []string         `json:"sources"`
	Sensors    []MonitorSensor  `json:"sensors"`
}
