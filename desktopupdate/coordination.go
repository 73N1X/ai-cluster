package desktopupdate

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

type SharedProgress struct {
	Downloaded int64     `json:"downloaded"`
	Total      int64     `json:"total"`
	UpdatedAt  time.Time `json:"updated_at"`
}

const sharedProgressFilename = "download-progress.json"

func validSharedProgress(
	p SharedProgress,
	now time.Time,
) bool {

	return p.Total > 0 &&
		p.Total <= binaryLimit &&
		p.Downloaded >= 0 &&
		p.Downloaded <= p.Total &&
		!p.UpdatedAt.IsZero() &&
		!p.UpdatedAt.After(now) &&
		now.Sub(p.UpdatedAt) <= 15*time.Second
}

// ReadSharedProgress is informational only.
// It must never authorize executable installation.
func ReadSharedProgress(
	root string,
) (SharedProgress, error) {

	var p SharedProgress

	raw, err := boundedFile(
		filepath.Join(root, sharedProgressFilename),
		4096,
	)

	if err != nil {
		return p, err
	}

	if err := json.Unmarshal(raw, &p); err != nil {
		return SharedProgress{}, err
	}

	if !validSharedProgress(p, time.Now()) {
		return SharedProgress{},
			fmt.Errorf("download progress unavailable or stale")
	}

	return p, nil
}

func writeSharedProgress(
	root string,
	p SharedProgress,
) error {

	if !validSharedProgress(p, time.Now()) {
		return fmt.Errorf("invalid download progress")
	}

	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}

	file, err := os.CreateTemp(
		root, ".progress-",
	)

	if err != nil {
		return err
	}

	name := file.Name()
	defer os.Remove(name)

	if _, err := file.Write(raw); err != nil {
		file.Close()
		return err
	}

	if err := file.Close(); err != nil {
		return err
	}

	return os.Rename(
		name,
		filepath.Join(root, sharedProgressFilename),
	)
}

func coordinatedStage(
	ctx context.Context,
	root string,
	installed uint64,
	key ed25519.PublicKey,
	progress Progress,
) (*PendingRelease, error) {

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}

	for {

		if err := ctx.Err(); err != nil {
			return nil, err
		}

		release, busy, err :=
			acquireDownloadGuard(root)

		if err != nil {
			return nil, err
		}

		if !busy {

			defer release()
			break
		}

		// Another compatible process is already
		// downloading. Observe its actual progress.
		if progress != nil {

			if p, err := ReadSharedProgress(root); err == nil {
				progress(p.Downloaded, p.Total)
			}
		}

		timer := time.NewTimer(
			500 * time.Millisecond,
		)

		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()

		case <-timer.C:
		}
	}

	progressPath := filepath.Join(
		root, sharedProgressFilename,
	)

	_ = os.Remove(progressPath)
	defer os.Remove(progressPath)

	var lastWrite time.Time

	report := func(downloaded, total int64) {

		now := time.Now()

		if lastWrite.IsZero() ||
			now.Sub(lastWrite) >= 500*time.Millisecond ||
			downloaded == total {

			_ = writeSharedProgress(root, SharedProgress{
				Downloaded: downloaded,
				Total:      total,
				UpdatedAt:  now.UTC(),
			})

			lastWrite = now
		}

		if progress != nil {
			progress(downloaded, total)
		}
	}

	client := newHTTPClient()
	defer client.CloseIdleConnections()

	// Keep the existing signature, size, hash and
	// immutable staging validation unchanged.
	return stage(
		ctx, client, origin,
		root, installed, key, report,
	)
}
