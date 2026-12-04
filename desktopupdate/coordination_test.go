package desktopupdate

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSharedDownloadProgress(t *testing.T) {

	root := t.TempDir()
	now := time.Now().UTC()

	sample := SharedProgress{
		Downloaded: 500,
		Total:      1000,
		UpdatedAt:  now,
	}

	if err := writeSharedProgress(
		root, sample,
	); err != nil {
		t.Fatal(err)
	}

	actual, err := ReadSharedProgress(root)

	if err != nil ||
		actual.Downloaded != 500 ||
		actual.Total != 1000 {

		t.Fatalf("incorrect progress: %+v %v", actual, err)
	}

	for _, invalid := range []SharedProgress{
		{Downloaded: -1, Total: 1000, UpdatedAt: now},
		{Downloaded: 1001, Total: 1000, UpdatedAt: now},
		{Downloaded: 1, Total: 0, UpdatedAt: now},
		{Downloaded: 1, Total: 1000,
			UpdatedAt: now.Add(-time.Minute)},
		{Downloaded: 1, Total: 1000,
			UpdatedAt: now.Add(time.Minute)},
	} {

		if validSharedProgress(invalid, now) {
			t.Fatalf("invalid progress accepted: %+v", invalid)
		}
	}

	if err := os.WriteFile(
		filepath.Join(root, sharedProgressFilename),
		[]byte("{corrupted"),
		0600,
	); err != nil {
		t.Fatal(err)
	}

	if _, err := ReadSharedProgress(root); err == nil {
		t.Fatal("corrupted progress accepted")
	}
}
