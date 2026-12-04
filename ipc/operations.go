package ipc

const MethodGetOperations = "ipc.getOperations"

type TransferSnapshot struct {
	ID string `json:"id"`

	Kind string `json:"kind"`
	Name string `json:"name"`

	State string `json:"state"`

	ReceivedBytes int64 `json:"received_bytes"`
	TotalBytes    int64 `json:"total_bytes"`

	BytesPerSecond *float64 `json:"bytes_per_second,omitempty"`
	ETASeconds     *float64 `json:"eta_seconds,omitempty"`

	StartedAt  string `json:"started_at"`
	UpdatedAt  string `json:"updated_at"`
	FinishedAt string `json:"finished_at,omitempty"`
}

type OperationEvent struct {
	At       string `json:"at"`
	Category string `json:"category"`
	Level    string `json:"level"`
	Message  string `json:"message"`
}

type OperationsSnapshot struct {
	Transfers  []TransferSnapshot `json:"transfers"`
	Events     []OperationEvent   `json:"events"`
	MeasuredAt string             `json:"measured_at"`
}
