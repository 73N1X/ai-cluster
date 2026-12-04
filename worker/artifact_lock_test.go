//go:build windows || linux

package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestArtifactLockContention(t *testing.T) {
	root := t.TempDir()
	digest := strings.Repeat("a", 64)

	release, err := acquireArtifactLock(
		context.Background(), root, digest,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer release()

	ctx, cancel := context.WithTimeout(
		context.Background(),
		350*time.Millisecond,
	)
	defer cancel()

	second, err := acquireArtifactLock(
		ctx, root, digest,
	)

	if second != nil {
		second()
		t.Fatal("Concurrent lock incorrectly acquired")
	}

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Unexpected lock error: %v", err)
	}

	release()
	release()

	retry, stop := context.WithTimeout(
		context.Background(), 3*time.Second,
	)
	defer stop()

	third, err := acquireArtifactLock(
		retry, root, digest,
	)
	if err != nil {
		t.Fatal("Lock not released:", err)
	}

	third()
}

func TestArtifactLocksIndependent(t *testing.T) {
	root := t.TempDir()

	ctx, cancel := context.WithTimeout(
		context.Background(), 3*time.Second,
	)
	defer cancel()

	first, err := acquireArtifactLock(
		ctx, root, strings.Repeat("a", 64),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer first()

	second, err := acquireArtifactLock(
		ctx, root, strings.Repeat("b", 64),
	)
	if err != nil {
		t.Fatal("Independent hash blocked:", err)
	}
	defer second()
}

func TestArtifactLockInvalidHash(t *testing.T) {
	release, err := acquireArtifactLock(
		context.Background(),
		t.TempDir(),
		"../invalid",
	)

	if release != nil {
		release()
		t.Fatal("Invalid hash accepted")
	}

	if err == nil {
		t.Fatal("Expected invalid hash error")
	}
}

func TestArtifactLockProcessHelper(t *testing.T) {
	root := os.Getenv("INFERION_TEST_LOCK_ROOT")
	if root == "" {
		return
	}

	release, err := acquireArtifactLock(
		context.Background(),
		root,
		strings.Repeat("c", 64),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer release()

	fmt.Println("ARTIFACT_LOCK_READY")

	// Hold the native lock until killed by the parent.
	time.Sleep(30 * time.Second)
}

func TestArtifactLockProcessCrashRecovery(t *testing.T) {
	root := t.TempDir()

	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	childCtx, stop := context.WithTimeout(
		context.Background(), 15*time.Second,
	)
	defer stop()

	cmd := exec.CommandContext(
		childCtx,
		executable,
		"-test.run=^TestArtifactLockProcessHelper$",
	)

	cmd.Env = append(
		os.Environ(),
		"INFERION_TEST_LOCK_ROOT="+root,
	)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}

	cmd.Stderr = os.Stderr

	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}

	waited := false

	defer func() {
		if !waited {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()

	ready := false
	scanner := bufio.NewScanner(stdout)

	for scanner.Scan() {
		if scanner.Text() == "ARTIFACT_LOCK_READY" {
			ready = true
			break
		}
	}

	if !ready {
		t.Fatal("Child process failed to acquire lock")
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		350*time.Millisecond,
	)

	release, err := acquireArtifactLock(
		ctx, root, strings.Repeat("c", 64),
	)
	cancel()

	if release != nil {
		release()
		t.Fatal("Cross-process lock was bypassed")
	}

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Unexpected contention error: %v", err)
	}

	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}

	_ = cmd.Wait()
	waited = true

	retry, finish := context.WithTimeout(
		context.Background(), 3*time.Second,
	)
	defer finish()

	release, err = acquireArtifactLock(
		retry, root, strings.Repeat("c", 64),
	)
	if err != nil {
		t.Fatal("Lock survived process termination:", err)
	}

	release()

	t.Log("Native lock recovered after process termination")
}
