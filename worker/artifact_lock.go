package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

func acquireArtifactLock(
	ctx context.Context,
	root string,
	digest string,
) (func(), error) {
	if !validArtifactHash(digest) {
		return nil, fmt.Errorf("invalid artifact lock hash")
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}

	path := filepath.Join(root, digest+".lock")

	file, err := os.OpenFile(
		path,
		os.O_CREATE|os.O_RDWR,
		0600,
	)
	if err != nil {
		return nil, err
	}

	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()

	for {
		if err := ctx.Err(); err != nil {
			file.Close()
			return nil, err
		}

		locked, err := tryArtifactFileLock(file)
		if err != nil {
			file.Close()
			return nil, err
		}

		if locked {
			var once sync.Once

			release := func() {
				once.Do(func() {
					unlockArtifactFile(file)
					file.Close()
				})
			}

			if err := ctx.Err(); err != nil {
				release()
				return nil, err
			}

			return release, nil
		}

		select {
		case <-ctx.Done():
			file.Close()
			return nil, ctx.Err()

		case <-ticker.C:
		}
	}
}
