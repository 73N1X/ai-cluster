package main

import (
	"context"
	"log"
	"path/filepath"
	"runtime"
	"time"
)

func runUpdateService(ctx context.Context, dir string) {
	if runtime.GOOS != "windows" {
		return
	}

	timer := time.NewTimer(15 * time.Second)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return

		case <-timer.C:
			manifest, err := checkForUpdate(ctx)

			if err != nil {
				log.Printf("Update check failed: %v", err)
			} else if manifest != nil {
				log.Printf(
					"New update available: %s (sequence %d)",
					manifest.Version,
					manifest.Sequence,
				)

				path, err := downloadUpdate(
					ctx,
					manifest,
					filepath.Join(dir, "updates", updateChannel),
				)

				if err != nil {
					log.Printf("Update download failed: %v", err)
				} else {
					log.Printf("Update downloaded and verified: %s", path)
					log.Print("Update staged successfully")
					return
				}
			}

			timer.Reset(5 * time.Minute)
		}
	}
}
