package desktopupdate

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
)

type legacyDesktop struct {
	Sequence uint64
	Size     int64
}

var legacyDesktopReleases = map[string]legacyDesktop{
	"ac0a7931f7026173771246fd8e875fac2408ed26860460c7e23a76dc0205720a": {Sequence: 1, Size: 12639232},
	"e563d0f31fe8e0950277b402da320dcae0d51a8c88dbe633ed9ce15831c62ec0": {Sequence: 2, Size: 12640256},
}

func LegacySequence(path string) (uint64, error) {

	info, err := os.Lstat(path)

	if err != nil {
		return 0, err
	}

	if !info.Mode().IsRegular() ||
		info.Size() <= 0 ||
		info.Size() > binaryLimit {

		return 0, fmt.Errorf("invalid Desktop executable")
	}

	f, err := os.Open(path)

	if err != nil {
		return 0, err
	}

	defer f.Close()

	hash := sha256.New()

	size, err := io.Copy(
		hash, io.LimitReader(f, binaryLimit+1),
	)

	if err != nil {
		return 0, err
	}

	release, found := legacyDesktopReleases[hex.EncodeToString(hash.Sum(nil))]

	if !found || release.Size != size {
		return 0, nil
	}

	return release.Sequence, nil
}
