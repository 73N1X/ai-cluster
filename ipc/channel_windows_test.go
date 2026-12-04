//go:build windows

package ipc

import "testing"

func TestReleaseChannelIsolation(t *testing.T) {
	master := "https://ipc-test.invalid"

	dev, err := PipeName(master, "dev")
	if err != nil {
		t.Fatal(err)
	}

	stable, err := PipeName(master, "stable")
	if err != nil {
		t.Fatal(err)
	}

	if dev == stable {
		t.Fatal("DEV and stable share IPC identity")
	}

	again, err := PipeName(master, "stable")
	if err != nil || again != stable {
		t.Fatal("Unstable IPC identity")
	}

	for _, channel := range []string{"prod", "", "invalid"} {
		if _, err := PipeName(master, channel); err == nil {
			t.Fatalf("Invalid channel accepted: %q", channel)
		}
	}

	devKey, err := sessionKeyPath(master, "dev")
	if err != nil {
		t.Fatal(err)
	}

	stableKey, err := sessionKeyPath(master, "stable")
	if err != nil {
		t.Fatal(err)
	}

	if devKey == stableKey {
		t.Fatal("Shared IPC key path")
	}
}
