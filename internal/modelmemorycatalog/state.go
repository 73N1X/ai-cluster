package modelmemorycatalog

import (
	"ai-cluster/internal/modelcatalog"
	"ai-cluster/protocol"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
)

type State struct {
	Sequence uint64 `json:"sequence"`
	SHA256   string `json:"sha256"`
}

// VerifyWithState authenticates the catalog and derives
// its state from the exact signed payload.
func VerifyWithState(
	data []byte,
	key ed25519.PublicKey,
	channel string,
	models *protocol.ModelCatalog,
) (*protocol.ModelMemoryCatalog, State, error) {

	catalog, err := Verify(
		data, key, channel, models,
	)

	if err != nil {
		return nil, State{}, err
	}

	var envelope struct {
		Payload   string `json:"payload"`
		Signature string `json:"signature"`
	}

	if err := modelcatalog.DecodeJSON(
		data, &envelope,
	); err != nil {
		return nil, State{}, err
	}

	payload, err := base64.StdEncoding.Strict().
		DecodeString(envelope.Payload)

	if err != nil {
		return nil, State{}, err
	}

	digest := sha256.Sum256(payload)

	state := State{
		Sequence: catalog.Sequence,
		SHA256:   hex.EncodeToString(digest[:]),
	}

	return catalog, state, nil
}

func ValidateState(state State) error {

	if state.Sequence == 0 ||
		state.Sequence > (1<<63)-1 ||
		len(state.SHA256) != 64 {

		return fmt.Errorf("invalid memory catalog state")
	}

	raw, err := hex.DecodeString(state.SHA256)

	if err != nil ||
		len(raw) != sha256.Size ||
		hex.EncodeToString(raw) != state.SHA256 {

		return fmt.Errorf("invalid memory catalog digest")
	}

	return nil
}

// CheckTransition validates a state transition.
// A nil previous state represents first installation.
// Callers must persist the accepted state atomically.
func CheckTransition(
	previous *State,
	next State,
) error {

	if err := ValidateState(next); err != nil {
		return err
	}

	if previous == nil {
		return nil
	}

	if err := ValidateState(*previous); err != nil {
		return err
	}

	if next.Sequence < previous.Sequence {

		return fmt.Errorf(
			"memory catalog downgrade rejected",
		)
	}

	if next.Sequence == previous.Sequence &&
		next.SHA256 != previous.SHA256 {

		return fmt.Errorf(
			"conflicting memory catalog sequence",
		)
	}

	return nil
}
