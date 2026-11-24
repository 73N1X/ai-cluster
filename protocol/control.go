package protocol

const ControlUpdateAvailable = "update_available"

type ControlEvent struct {
	Type     string `json:"type"`
	Channel  string `json:"channel"`
	Sequence uint64 `json:"sequence"`
	Version  string `json:"version"`
}
