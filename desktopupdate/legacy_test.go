package desktopupdate

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func TestLegacyDesktopEligibility(t *testing.T) {

	binary := []byte("legacy Desktop fixture")
	digest := sha256.Sum256(binary)
	hash := hex.EncodeToString(digest[:])

	legacyDesktopReleases[hash] = legacyDesktop{
		Sequence: 1,
		Size:     int64(len(binary)),
	}

	defer delete(legacyDesktopReleases, hash)

	path := filepath.Join(
		t.TempDir(), "InferionDesktop.exe",
	)

	if err := os.WriteFile(
		path, binary, 0600,
	); err != nil {
		t.Fatal(err)
	}

	sequence, err := LegacySequence(path)

	if err != nil || sequence != 1 {
		t.Fatal("Trusted legacy binary rejected")
	}

	if err := os.WriteFile(
		path, []byte("modified executable"), 0600,
	); err != nil {
		t.Fatal(err)
	}

	sequence, err = LegacySequence(path)

	if err != nil || sequence != 0 {
		t.Fatal("Unknown executable accepted")
	}
}
