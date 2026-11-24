package main

import (
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var installerDirectoryPattern = regexp.MustCompile(
	`^\.cluster-update-[0-9]+$`,
)

func cleanupCompletedInstallers() {
	executable, err := os.Executable()
	if err != nil {
		return
	}

	root := filepath.Dir(executable)

	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}

	activeReady := os.Getenv("AI_CLUSTER_UPDATE_READY")

	for _, entry := range entries {
		if !entry.IsDir() ||
			!installerDirectoryPattern.MatchString(entry.Name()) {
			continue
		}

		dir := filepath.Join(root, entry.Name())

		if activeReady != "" &&
			strings.EqualFold(
				filepath.Clean(activeReady),
				filepath.Join(dir, "worker.ready"),
			) {
			continue
		}

		marker := filepath.Join(dir, "installer.completed")

		info, err := os.Stat(marker)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}

		if time.Since(info.ModTime()) < time.Minute {
			continue
		}

		if _, err := os.Stat(filepath.Join(dir, "previous.exe")); !os.IsNotExist(err) {
			continue
		}

		helper := filepath.Join(dir, "installer.exe")

		if err := os.Remove(helper); err != nil &&
			!os.IsNotExist(err) {
			continue
		}

		for _, name := range []string{
			"installer.ready",
			"worker.ready",
			"manifest.json",
			"installer.completed",
		} {
			_ = os.Remove(filepath.Join(dir, name))
		}

		if err := os.Remove(dir); err == nil {
			log.Printf("Completed installer cleaned: %s", entry.Name())
		}
	}
}
