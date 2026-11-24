package main

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"time"
)

func runUpdateService(ctx context.Context, dir string, stop context.CancelFunc) {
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
			if ready := os.Getenv("AI_CLUSTER_UPDATE_READY"); ready != "" {
				if _, err := os.Stat(ready); err != nil {
					timer.Reset(5 * time.Second)
					continue
				}
			}

			manifest, err := checkForUpdate(ctx)

			if err != nil {
				log.Printf("Update check failed: %v", err)
			} else if manifest != nil &&
				strconv.FormatUint(manifest.Sequence, 10) != os.Getenv("AI_CLUSTER_SKIP_SEQUENCE") {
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
					installErr := launchUpdateInstaller(ctx, path, manifest)

					if err := os.Remove(path); err != nil {
						log.Printf("Update staging cleanup: %v", err)
					}

					if err := installErr; err != nil {
						log.Printf("Update installer failed: %v", err)
					} else {
						log.Print("Installer ready; shutting down Worker")
						stop()
						return
					}
				}
			}

			timer.Reset(5 * time.Minute)
		}
	}
}
