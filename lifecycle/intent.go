package lifecycle

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type IntentStore struct {
	directory string
	marker    string
}

// Each master and release channel has an independent
// lifecycle identity.
//
// Missing marker preserves legacy automatic startup.
// Existing marker means that the user requested Stop.
//
// A directory is used as an atomic presence marker:
// no partially written JSON can be interpreted as
// an instruction to start the Worker.
func NewIntentStore(
	configDir string,
	master string,
	channel string,
) (*IntentStore, error) {

	if strings.TrimSpace(configDir) == "" {
		return nil, fmt.Errorf(
			"missing lifecycle configuration directory",
		)
	}

	master = strings.TrimRight(
		strings.TrimSpace(master),
		"/",
	)

	if master == "" ||
		strings.ContainsAny(master, "\r\n\x00") {

		return nil, fmt.Errorf(
			"invalid lifecycle master identity",
		)
	}

	switch channel {
	case "stable", "dev":

	default:
		return nil, fmt.Errorf(
			"invalid lifecycle release channel",
		)
	}

	root, err := filepath.Abs(configDir)

	if err != nil {
		return nil, err
	}

	sum := sha256.Sum256(
		[]byte(channel + "\n" + master),
	)

	directory := filepath.Join(
		root,
		"lifecycle",
	)

	return &IntentStore{
		directory: directory,

		marker: filepath.Join(
			directory,
			fmt.Sprintf("%x.stopped", sum),
		),
	}, nil
}

// Stopped returns true when execution was explicitly
// disabled by the user.
//
// Storage errors are returned instead of silently
// granting permission to start.
func (s *IntentStore) Stopped() (bool, error) {

	if s == nil || s.marker == "" {
		return true, fmt.Errorf(
			"invalid lifecycle intent store",
		)
	}

	// Validate the parent first. An invalid parent
	// must not be mistaken for a missing marker.
	parent, err := os.Lstat(s.directory)

	if os.IsNotExist(err) {
		return false, nil
	}

	if err != nil {
		return true, err
	}

	if !parent.IsDir() {
		return true, fmt.Errorf(
			"invalid lifecycle storage directory",
		)
	}

	info, err := os.Lstat(s.marker)

	if os.IsNotExist(err) {
		return false, nil
	}

	if err != nil {
		return true, err
	}

	if !info.IsDir() {
		return true, fmt.Errorf(
			"invalid lifecycle stop marker",
		)
	}

	return true, nil
}

// MayStart is fail-closed: unreadable lifecycle state
// does not authorize automatic process launches.
func (s *IntentStore) MayStart() (bool, error) {
	stopped, err := s.Stopped()

	if err != nil {
		return false, err
	}

	return !stopped, nil
}

func (s *IntentStore) SetStopped(stopped bool) error {

	if s == nil || s.marker == "" {
		return fmt.Errorf(
			"invalid lifecycle intent store",
		)
	}

	if stopped {

		if err := os.MkdirAll(
			s.directory,
			0700,
		); err != nil {
			return err
		}

		if _, err := s.Stopped(); err != nil {
			return err
		}

		err := os.Mkdir(
			s.marker,
			0700,
		)

		if os.IsExist(err) {

			current, readErr := s.Stopped()

			if readErr != nil {
				return readErr
			}

			if current {
				return nil
			}

			return fmt.Errorf(
				"lifecycle marker changed concurrently",
			)
		}

		return err
	}

	current, err := s.Stopped()

	if err != nil {
		return err
	}

	if !current {
		return nil
	}

	// Never recursively delete the marker directory.
	// Unexpected contents must be investigated.
	err = os.Remove(s.marker)

	if os.IsNotExist(err) {
		return nil
	}

	return err
}
