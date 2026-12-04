package lifecycle

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

var ErrWorkerStopped = errors.New(
	"Worker was stopped by the user",
)

// UserIntentStore is shared by the installed Worker,
// Desktop and the independent update helper.
func UserIntentStore(
	master string,
	channel string,
) (*IntentStore, error) {

	root, err := os.UserConfigDir()

	if err != nil {
		return nil, err
	}

	return NewIntentStore(
		filepath.Join(root, "InferionStable"),
		master,
		channel,
	)
}

func InstallationIdentity(
	executable string,
) (string, error) {

	absolute, err := filepath.Abs(executable)

	if err != nil {
		return "", err
	}

	return strings.ToLower(
		filepath.Clean(absolute),
	), nil
}

// PrepareLaunch never clears a Stop marker for an
// automatic launch.
//
// Explicit starts may clear the marker after the
// caller has acquired its installation guard and
// confirmed that no Worker is already active.
func PrepareLaunch(
	store *IntentStore,
	explicit bool,
) error {

	if explicit {
		return store.SetStopped(false)
	}

	allowed, err := store.MayStart()

	if err != nil {
		return err
	}

	if !allowed {
		return ErrWorkerStopped
	}

	return nil
}
