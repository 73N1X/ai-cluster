package lifecycle

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

const fixtureMaster = "https://fixture.invalid"

func testStore(
	t *testing.T,
	root string,
	master string,
	channel string,
) *IntentStore {

	t.Helper()

	store, err := NewIntentStore(
		root,
		master,
		channel,
	)

	if err != nil {
		t.Fatal(err)
	}

	return store
}

func assertMayStart(
	t *testing.T,
	store *IntentStore,
	expected bool,
) {
	t.Helper()

	allowed, err := store.MayStart()

	if err != nil {
		t.Fatal(err)
	}

	if allowed != expected {
		t.Fatalf(
			"MayStart=%v, expected=%v",
			allowed,
			expected,
		)
	}
}

func TestIntentLegacyDefault(t *testing.T) {

	store := testStore(
		t,
		t.TempDir(),
		fixtureMaster,
		"stable",
	)

	assertMayStart(t, store, true)
}

func TestIntentStopPersistsAcrossInstances(t *testing.T) {

	root := t.TempDir()

	first := testStore(
		t, root, fixtureMaster, "stable",
	)

	if err := first.SetStopped(true); err != nil {
		t.Fatal(err)
	}

	second := testStore(
		t, root, fixtureMaster, "stable",
	)

	assertMayStart(t, second, false)

	if err := second.SetStopped(false); err != nil {
		t.Fatal(err)
	}

	assertMayStart(t, first, true)
}

func TestIntentIdempotentTransitions(t *testing.T) {

	store := testStore(
		t,
		t.TempDir(),
		fixtureMaster,
		"stable",
	)

	for i := 0; i < 10; i++ {

		if err := store.SetStopped(true); err != nil {
			t.Fatal(err)
		}
	}

	assertMayStart(t, store, false)

	for i := 0; i < 10; i++ {

		if err := store.SetStopped(false); err != nil {
			t.Fatal(err)
		}
	}

	assertMayStart(t, store, true)
}

func TestIntentChannelIsolation(t *testing.T) {

	root := t.TempDir()

	stable := testStore(
		t, root, fixtureMaster, "stable",
	)

	dev := testStore(
		t, root, fixtureMaster, "dev",
	)

	if err := stable.SetStopped(true); err != nil {
		t.Fatal(err)
	}

	assertMayStart(t, stable, false)
	assertMayStart(t, dev, true)
}

func TestIntentMasterIsolation(t *testing.T) {

	root := t.TempDir()

	first := testStore(
		t, root, fixtureMaster, "stable",
	)

	second := testStore(
		t,
		root,
		"https://another.invalid",
		"stable",
	)

	if err := first.SetStopped(true); err != nil {
		t.Fatal(err)
	}

	assertMayStart(t, first, false)
	assertMayStart(t, second, true)
}

func TestIntentNormalizedMaster(t *testing.T) {

	root := t.TempDir()

	first := testStore(
		t, root, fixtureMaster, "stable",
	)

	second := testStore(
		t, root, fixtureMaster+"/", "stable",
	)

	if err := first.SetStopped(true); err != nil {
		t.Fatal(err)
	}

	assertMayStart(t, second, false)
}

func TestIntentConcurrentStop(t *testing.T) {

	root := t.TempDir()

	var group sync.WaitGroup

	for i := 0; i < 64; i++ {

		group.Add(1)

		go func() {
			defer group.Done()

			store, err := NewIntentStore(
				root,
				fixtureMaster,
				"stable",
			)

			if err != nil {
				t.Error(err)
				return
			}

			if err := store.SetStopped(true); err != nil {
				t.Error(err)
			}
		}()
	}

	group.Wait()

	store := testStore(
		t, root, fixtureMaster, "stable",
	)

	assertMayStart(t, store, false)
}

func TestIntentInvalidMarkerFailsClosed(t *testing.T) {

	store := testStore(
		t,
		t.TempDir(),
		fixtureMaster,
		"stable",
	)

	if err := os.MkdirAll(
		store.directory,
		0700,
	); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(
		store.marker,
		[]byte("unexpected"),
		0600,
	); err != nil {
		t.Fatal(err)
	}

	allowed, err := store.MayStart()

	if err == nil || allowed {
		t.Fatal("invalid marker authorized startup")
	}

	if err := store.SetStopped(false); err == nil {
		t.Fatal("invalid marker removed silently")
	}
}

func TestIntentInvalidDirectoryFailsClosed(t *testing.T) {

	root := t.TempDir()

	store := testStore(
		t, root, fixtureMaster, "stable",
	)

	if err := os.WriteFile(
		filepath.Join(root, "lifecycle"),
		[]byte("unexpected"),
		0600,
	); err != nil {
		t.Fatal(err)
	}

	allowed, err := store.MayStart()

	if err == nil || allowed {
		t.Fatal("invalid storage authorized startup")
	}
}

func TestIntentDoesNotDeleteUnexpectedContents(t *testing.T) {

	store := testStore(
		t,
		t.TempDir(),
		fixtureMaster,
		"stable",
	)

	if err := store.SetStopped(true); err != nil {
		t.Fatal(err)
	}

	unexpected := filepath.Join(
		store.marker,
		"unexpected.txt",
	)

	if err := os.WriteFile(
		unexpected,
		[]byte("preserve"),
		0600,
	); err != nil {
		t.Fatal(err)
	}

	if err := store.SetStopped(false); err == nil {
		t.Fatal("nonempty stop marker removed")
	}

	if _, err := os.Stat(unexpected); err != nil {
		t.Fatal("unexpected content was deleted")
	}

	assertMayStart(t, store, false)
}

func TestIntentInvalidIdentity(t *testing.T) {

	root := t.TempDir()

	for _, channel := range []string{
		"",
		"unknown",
		"../stable",
	} {
		if _, err := NewIntentStore(
			root,
			fixtureMaster,
			channel,
		); err == nil {

			t.Fatal("invalid channel accepted")
		}
	}

	if _, err := NewIntentStore(
		root, "", "stable",
	); err == nil {
		t.Fatal("empty master accepted")
	}

	if _, err := NewIntentStore(
		"", fixtureMaster, "stable",
	); err == nil {
		t.Fatal("empty config directory accepted")
	}
}
