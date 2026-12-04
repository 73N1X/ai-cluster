//go:build windows

package main

import (
	"ai-cluster/desktopupdate"
	"ai-cluster/lifecycle"
	"context"
	"crypto/ed25519"
	"crypto/x509"
	_ "embed"
	"encoding/pem"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
)

//go:embed update-public.pem
var desktopMigrationPEM []byte

const desktopMigrationInstance = "inferion-desktop-stable-local-ui"

func desktopMigrationKey() (ed25519.PublicKey, error) {

	block, _ := pem.Decode(desktopMigrationPEM)

	if block == nil {
		return nil, fmt.Errorf("invalid Desktop signing key")
	}

	value, err := x509.ParsePKIXPublicKey(block.Bytes)

	if err != nil {
		return nil, err
	}

	key, ok := value.(ed25519.PublicKey)

	if !ok || len(key) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("invalid Ed25519 key")
	}

	return key, nil
}

func managedMigrationTarget() (string, error) {

	local := os.Getenv("LOCALAPPDATA")

	if local == "" || !filepath.IsAbs(local) {
		return "", fmt.Errorf("LOCALAPPDATA unavailable")
	}

	directory := filepath.Join(
		local, "Inferion", "Stable",
	)

	current, err := os.Executable()

	if err != nil {
		return "", err
	}

	expected := filepath.Join(
		directory, "InferionWorker.exe",
	)

	if !strings.EqualFold(
		filepath.Clean(current),
		filepath.Clean(expected),
	) {
		return "", fmt.Errorf("unmanaged Worker installation")
	}

	return filepath.Join(
		directory, "InferionDesktop.exe",
	), nil
}

func migrateLegacyDesktop(
	ctx context.Context,
	target string,
	legacy uint64,
	pending *desktopupdate.PendingRelease,
	key ed25519.PublicKey,
) (bool, error) {

	if pending == nil ||
		pending.Manifest.Sequence < 3 ||
		pending.Manifest.Sequence <= legacy {

		return false, fmt.Errorf("invalid Desktop migration candidate")
	}

	identity, err := lifecycle.InstallationIdentity(target)

	if err != nil {
		return false, err
	}

	releaseGuard, err :=
		lifecycle.AcquireInstallationGuard(identity)

	if err != nil {
		return false, nil
	}

	defer releaseGuard()

	releaseDesktop, err := acquireWorkerInstance(
		desktopMigrationInstance,
	)

	if err != nil {
		// Desktop is still open or another operation
		// owns the instance guard.
		return false, nil
	}

	defer releaseDesktop()

	current, err := desktopupdate.LegacySequence(target)

	if err != nil {
		return false, err
	}

	if current == 0 {
		// Already migrated or no longer a trusted
		// legacy executable. Never overwrite it.
		return true, nil
	}

	if current != legacy {
		return false, fmt.Errorf("legacy Desktop changed")
	}

	root := filepath.Dir(pending.Directory)

	rejected := filepath.Join(
		root,
		fmt.Sprintf("rejected-%d", pending.Manifest.Sequence),
	)

	if _, err := os.Lstat(rejected); !os.IsNotExist(err) {
		return false, fmt.Errorf("Desktop release rejected")
	}

	file, err := os.Open(
		filepath.Join(pending.Directory, "manifest.json"),
	)

	if err != nil {
		return false, err
	}

	raw, readErr := io.ReadAll(
		io.LimitReader(file, 65537),
	)

	closeErr := file.Close()

	if readErr != nil {
		return false, readErr
	}

	if closeErr != nil {
		return false, closeErr
	}

	manifest, err := desktopupdate.VerifyManifest(raw, key)

	if err != nil || manifest != pending.Manifest {
		return false, fmt.Errorf("staged manifest changed")
	}

	if err := ctx.Err(); err != nil {
		return false, err
	}

	dir, err := os.MkdirTemp(
		filepath.Dir(target),
		".desktop-migration-",
	)

	if err != nil {
		return false, err
	}

	retain := false

	defer func() {
		if !retain {
			_ = os.RemoveAll(dir)
		}
	}()

	candidate := filepath.Join(dir, "candidate.exe")
	backup := filepath.Join(dir, "previous.exe")

	if err := copyUpdateFile(
		pending.Binary, candidate,
	); err != nil {
		return false, err
	}

	if err := desktopupdate.VerifyBinary(
		candidate, manifest,
	); err != nil {
		return false, err
	}

	if err := copyUpdateFile(target, backup); err != nil {
		return false, err
	}

	sequence, err := desktopupdate.LegacySequence(backup)

	if err != nil || sequence != legacy {
		return false, fmt.Errorf("legacy backup verification failed")
	}

	if err := os.WriteFile(
		filepath.Join(dir, "manifest.json"),
		raw, 0600,
	); err != nil {
		return false, err
	}

	if err := ctx.Err(); err != nil {
		return false, err
	}

	retain = true

	if err := replaceUpdateFile(
		candidate, target,
	); err != nil {
		return false, err
	}

	if err := desktopupdate.VerifyBinary(
		target, manifest,
	); err != nil {

		restore := filepath.Join(dir, "restore.exe")

		if restoreErr := copyUpdateFile(
			backup, restore,
		); restoreErr != nil {

			return false, fmt.Errorf(
				"Desktop backup retained at %s: %w",
				backup, restoreErr,
			)
		}

		if restoreErr := replaceUpdateFile(
			restore, target,
		); restoreErr != nil {

			return false, fmt.Errorf(
				"Desktop restore failed; backup at %s: %w",
				backup, restoreErr,
			)
		}

		return false, err
	}

	log.Printf(
		"Desktop migration completed: %s / sequence %d; backup=%s",
		manifest.Version,
		manifest.Sequence,
		backup,
	)

	// Do not launch Desktop or interrupt Worker.
	return true, nil
}

func runDesktopLegacyMigration(
	ctx context.Context,
	master string,
) {

	if updateChannel != "stable" ||
		master != "https://clusternode.prestapp.xyz" {
		return
	}

	target, err := managedMigrationTarget()

	if err != nil {
		return
	}

	legacy, err := desktopupdate.LegacySequence(target)

	if err != nil || legacy == 0 {
		return
	}

	key, err := desktopMigrationKey()

	if err != nil {
		log.Printf("Desktop migration key: %v", err)
		return
	}

	root := filepath.Join(
		filepath.Dir(target),
		".desktop-updates",
	)

	var pending *desktopupdate.PendingRelease
	var nextCheck time.Time

	ticker := time.NewTicker(3 * time.Second)

	defer ticker.Stop()

	for ctx.Err() == nil {

		if !time.Now().Before(nextCheck) {

			release, err := desktopupdate.Stage(
				ctx, root, 2, key, nil,
			)

			nextCheck = time.Now().Add(5 * time.Minute)

			if err != nil {

				pending = nil

				log.Printf(
					"Desktop migration download: %v",
					err,
				)

			} else {

				pending = release

				if pending != nil {

					log.Printf(
						"Desktop %s verified; waiting for Desktop to close",
						pending.Manifest.Version,
					)
				}
			}
		}

		if pending != nil {

			done, err := migrateLegacyDesktop(
				ctx, target, legacy, pending, key,
			)

			if done {
				return
			}

			if err != nil {

				log.Printf(
					"Desktop migration deferred: %v",
					err,
				)

				pending = nil
			}
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
