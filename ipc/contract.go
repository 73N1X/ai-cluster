// Package ipc provides shared contracts for local inter-process
// communication between the Inferion Worker and Inferion Desktop.
// It is intentionally not under internal/ so the desktop module
// can import it via a replace directive.
package ipc

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"fmt"
)

// ProtocolVersion is the current IPC protocol version.
const ProtocolVersion = 1

// MaxMessageSize is the hard limit on IPC payload size (64 KiB).
const MaxMessageSize = 64 * 1024

// FrameHeaderSize is the size of the length prefix (uint32 big-endian).
const FrameHeaderSize = 4

// Method names for IPC v1 (read-only API).
const (
	MethodGetProtocolInfo     = "ipc.getProtocolInfo"
	MethodGetWorkerVersion    = "ipc.getWorkerVersion"
	MethodGetWorkerStatus     = "ipc.getWorkerStatus"
	MethodGetConnectionStatus = "ipc.getConnectionStatus"
	MethodGetHardwareSnapshot = "ipc.getHardwareSnapshot"
)

// Message is the IPC wire format. Callers frame it with Frame()
// and parse with ReadFrame().
type Message struct {
	ID      string          `json:"id"`
	Type    string          `json:"type"` // "request" or "response"
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *Error          `json:"error,omitempty"`
	Version int             `json:"version"`
}

// Error is a structured IPC error.
type Error struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

const (
	ErrCodeInvalidRequest   = -32600
	ErrCodeMethodNotFound   = -32601
	ErrCodeInvalidParams    = -32602
	ErrCodeInternal         = -32603
	ErrCodeProtocolVersion  = -32604
	ErrCodeUnauthorized     = -32605
	ErrCodeTimeout          = -32606
	ErrCodeConnectionClosed = -32607
)

// ProtocolInfo describes the IPC protocol and worker identity.
type ProtocolInfo struct {
	ProtocolVersion int    `json:"protocol_version"`
	WorkerVersion   string `json:"worker_version"`
	IPCVersion      int    `json:"ipc_version"`
	Channel         string `json:"channel"`
	Master          string `json:"master"`
}

// WorkerVersion reports the worker build version.
type WorkerVersion struct {
	Version         string `json:"version"`
	ReleaseSequence string `json:"release_sequence"`
	Channel         string `json:"channel"`
}

// WorkerStatus reports registration and availability state.
type WorkerStatus struct {
	HeartbeatAt string `json:"heartbeat_at,omitempty"`
	Registered  bool   `json:"registered"`
	Available   bool   `json:"available"`
	Connected   bool   `json:"connected"`
	LatencyMS   int    `json:"latency_ms"`
}

// ConnectionStatus reports network and control channel state.
type ConnectionStatus struct {
	HTTPMaster     bool   `json:"http_master"`
	ControlWS      bool   `json:"control_websocket"`
	PrivateNetwork bool   `json:"private_network"`
	InferenceReady bool   `json:"inference_ready"`
	Address        string `json:"address,omitempty"`
	UpdatedAt      string `json:"updated_at,omitempty"`
}

// HardwareSnapshot reports GPU and compute telemetry from the
// existing hardware cache (no new probes are triggered).
type HardwareSnapshot struct {
	InferenceUsage *InferenceUsageSnapshot `json:"inference_usage,omitempty"`
	System         *SystemSensors          `json:"system,omitempty"`
	GPUs           []GPUSnapshot           `json:"gpus"`
	Compute        *ComputeSnapshot        `json:"compute,omitempty"`
}

// GPUSnapshot is a sanitized DTO for GPU information.
type GPUSnapshot struct {
	Sensors           *GPUSensors `json:"sensors,omitempty"`
	Name              string      `json:"name"`
	Vendor            string      `json:"vendor"`
	Backend           string      `json:"backend"`
	VRAMTotalMB       uint64      `json:"vram_total_mb"`
	VRAMFreeMB        uint64      `json:"vram_free_mb"`
	UUID              string      `json:"uuid,omitempty"`
	DriverVersion     string      `json:"driver_version,omitempty"`
	ComputeCapability string      `json:"compute_capability,omitempty"`
}

// ComputeSnapshot is a sanitized DTO for compute telemetry.
// Fields are nil when telemetry is not available or not yet measured.
type ComputeSnapshot struct {
	RuntimeReady           bool             `json:"runtime_ready"`
	CUDAInitialized        bool             `json:"cuda_initialized"`
	VulkanInitialized      bool             `json:"vulkan_initialized"`
	RuntimeRecoveryPending bool             `json:"runtime_recovery_pending"`
	ModelRecoveryPending   bool             `json:"model_recovery_pending"`
	MeasuredAt             string           `json:"measured_at,omitempty"`
	Models                 []ModelSnapshot  `json:"models"`
	Engines                []EngineSnapshot `json:"engines"`
	CPULoadPct             *float64         `json:"cpu_load_pct,omitempty"`
	RAMUsedMB              *uint64          `json:"ram_used_mb,omitempty"`
	RAMTotalMB             *uint64          `json:"ram_total_mb,omitempty"`
	DiskFreeMB             *uint64          `json:"disk_free_mb,omitempty"`
	DiskTotalMB            *uint64          `json:"disk_total_mb,omitempty"`
}

// NewRequest creates a request message.
func NewRequest(method string, params any) (*Message, error) {
	var p json.RawMessage
	if params != nil {
		b, err := json.Marshal(params)
		if err != nil {
			return nil, err
		}
		p = b
	}
	id, err := newID()
	if err != nil {
		return nil, err
	}
	return &Message{
		ID:      id,
		Type:    "request",
		Method:  method,
		Params:  p,
		Version: ProtocolVersion,
	}, nil
}

// NewResponse creates a successful response message.
func NewResponse(id string, result any) (*Message, error) {
	var r json.RawMessage
	if result != nil {
		b, err := json.Marshal(result)
		if err != nil {
			return nil, err
		}
		r = b
	}
	return &Message{
		ID:      id,
		Type:    "response",
		Result:  r,
		Version: ProtocolVersion,
	}, nil
}

// NewErrorResponse creates an error response message.
func NewErrorResponse(id string, code int, msg string) *Message {
	return &Message{
		ID:      id,
		Type:    "response",
		Error:   &Error{Code: code, Message: msg},
		Version: ProtocolVersion,
	}
}

// ValidateMethod returns true if the method is a known IPC v1 method.
func ValidateMethod(method string) bool {
	if IsManagementMethod(method) {
		return true
	}

	switch method {
	case MethodGetOperations,
		MethodGetProtocolInfo,
		MethodGetWorkerVersion,
		MethodGetWorkerStatus,
		MethodGetConnectionStatus,
		MethodGetHardwareSnapshot:
		return true
	}
	return false
}

// newID generates a unique request ID using crypto/rand.
func newID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", b), nil
}

// Frame encodes a Message into a length-prefixed byte frame.
// The frame is FrameHeaderSize + len(payload) bytes.
func Frame(msg *Message) ([]byte, error) {
	payload, err := json.Marshal(msg)
	if err != nil {
		return nil, err
	}
	if len(payload) > MaxMessageSize {
		return nil, fmt.Errorf("message exceeds max size: %d > %d", len(payload), MaxMessageSize)
	}
	frame := make([]byte, FrameHeaderSize+len(payload))
	binary.BigEndian.PutUint32(frame[:FrameHeaderSize], uint32(len(payload)))
	copy(frame[FrameHeaderSize:], payload)
	return frame, nil
}

// ReadFrame reads a length-prefixed frame from the provided reader function.
// The reader must return exactly n bytes when called with n.
// MaxMessageSize is enforced before allocating the payload buffer.
func ReadFrame(readN func(int) ([]byte, error)) (*Message, error) {
	header, err := readN(FrameHeaderSize)
	if err != nil {
		return nil, err
	}
	if len(header) < FrameHeaderSize {
		return nil, fmt.Errorf("incomplete frame header: %d bytes", len(header))
	}
	size := binary.BigEndian.Uint32(header[:FrameHeaderSize])
	if size > MaxMessageSize {
		return nil, fmt.Errorf("frame too large: %d bytes (max %d)", size, MaxMessageSize)
	}
	if size == 0 {
		return nil, fmt.Errorf("empty frame payload")
	}
	payload, err := readN(int(size))
	if err != nil {
		return nil, err
	}
	if len(payload) != int(size) {
		return nil, fmt.Errorf("frame payload mismatch: got %d bytes, expected %d", len(payload), size)
	}
	var msg Message
	if err := json.Unmarshal(payload, &msg); err != nil {
		return nil, fmt.Errorf("invalid JSON payload: %w", err)
	}
	return &msg, nil
}

// Local UI-safe model/engine status. No prompts, credentials, paths or job payloads.
type ModelSnapshot struct {
	ID         string `json:"id"`
	Revision   string `json:"revision"`
	Installed  bool   `json:"installed"`
	Verified   bool   `json:"verified"`
	TotalBytes int64  `json:"total_bytes"`
}
type EngineSnapshot struct {
	State             string `json:"state"`
	Backend           string `json:"backend"`
	GPUUUID           string `json:"gpu_uuid"`
	RuntimeID         string `json:"runtime_id"`
	ModelID           string `json:"model_id"`
	ContextTokens     int    `json:"context_tokens"`
	CompletedRequests uint64 `json:"completed_requests"`
	ReusedRequests    uint64 `json:"reused_requests"`
}
