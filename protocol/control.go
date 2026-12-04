package protocol

const ControlUpdateAvailable = "update_available"

type ControlEvent struct {
	Delta     *InferenceStreamDelta   `json:"delta,omitempty"`
	Inference *InferenceStreamControl `json:"inference,omitempty"`

	Type     string `json:"type"`
	Channel  string `json:"channel"`
	Sequence uint64 `json:"sequence"`
	Version  string `json:"version"`
}
