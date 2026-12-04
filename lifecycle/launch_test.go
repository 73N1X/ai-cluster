package lifecycle

import (
	"errors"
	"os"
	"testing"
)

func TestLaunchAutomaticRespectsStop(t *testing.T) {

	store := testStore(
		t,
		t.TempDir(),
		fixtureMaster,
		"stable",
	)

	if err := PrepareLaunch(store, false); err != nil {
		t.Fatal(err)
	}

	if err := store.SetStopped(true); err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 10; i++ {

		err := PrepareLaunch(store, false)

		if !errors.Is(err, ErrWorkerStopped) {
			t.Fatalf(
				"automatic launch ignored Stop: %v",
				err,
			)
		}
	}

	assertMayStart(t, store, false)
}

func TestLaunchExplicitClearsStop(t *testing.T) {

	store := testStore(
		t,
		t.TempDir(),
		fixtureMaster,
		"stable",
	)

	if err := store.SetStopped(true); err != nil {
		t.Fatal(err)
	}

	if err := PrepareLaunch(store, true); err != nil {
		t.Fatal(err)
	}

	assertMayStart(t, store, true)
}

func TestLaunchInvalidStateFailsClosed(t *testing.T) {

	store := testStore(
		t,
		t.TempDir(),
		fixtureMaster,
		"stable",
	)

	if err := os.WriteFile(
		store.directory,
		[]byte("invalid"),
		0600,
	); err != nil {
		t.Fatal(err)
	}

	for _, explicit := range []bool{false, true} {

		if err := PrepareLaunch(
			store, explicit,
		); err == nil {

			t.Fatal(
				"invalid lifecycle state authorized launch",
			)
		}
	}
}

func TestLaunchInstallationIdentity(t *testing.T) {

	first, err := InstallationIdentity(
		"./InferionWorker.exe",
	)

	if err != nil {
		t.Fatal(err)
	}

	second, err := InstallationIdentity(
		"inferionworker.exe",
	)

	if err != nil {
		t.Fatal(err)
	}

	if first != second {
		t.Fatal("installation identity inconsistent")
	}
}
