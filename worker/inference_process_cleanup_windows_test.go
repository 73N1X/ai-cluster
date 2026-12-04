//go:build windows

package main

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

const elasticWindowsTreeRoleEnv = "INFERION_ELASTIC_TEST_TREE_ROLE"

const elasticWindowsTreeDirEnv = "INFERION_ELASTIC_TEST_TREE_DIR"

// A real descendant process is created inside the
// supervisor's Windows Job Object.
func TestElasticWindowsProcessTreeHelper(
	t *testing.T,
) {

	role := os.Getenv(
		elasticWindowsTreeRoleEnv,
	)

	if role == "" {
		return
	}

	if role == "child" {

		for {
			time.Sleep(time.Second)
		}
	}

	if role != "root" {
		t.Fatal("invalid helper role")
	}

	dir := os.Getenv(
		elasticWindowsTreeDirEnv,
	)

	executable, err := os.Executable()

	if err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(
		executable,
		"-test.run=^TestElasticWindowsProcessTreeHelper$",
	)

	for _, entry := range os.Environ() {

		if strings.HasPrefix(
			strings.ToUpper(entry),
			elasticWindowsTreeRoleEnv+"=",
		) {
			continue
		}

		cmd.Env = append(cmd.Env, entry)
	}

	cmd.Env = append(
		cmd.Env,
		elasticWindowsTreeRoleEnv+"=child",
	)

	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}

	pid := cmd.Process.Pid

	if err := cmd.Process.Release(); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(
		filepath.Join(dir, "child.pid"),
		[]byte(strconv.Itoa(pid)),
		0600,
	); err != nil {

		t.Fatal(err)
	}

	// The test can let the root exit naturally while
	// its descendant is still running.
	for {

		if _, err := os.Stat(
			filepath.Join(dir, "release-root"),
		); err == nil {

			return
		}

		time.Sleep(20 * time.Millisecond)
	}
}

func TestElasticWindowsProcessTreeCleanup(
	t *testing.T,
) {

	for _, mode := range []string{
		"explicit-stop",
		"context-cancel",
		"natural-root-exit",
	} {

		t.Run(mode, func(t *testing.T) {

			dir := t.TempDir()

			executable, err := os.Executable()

			if err != nil {
				t.Fatal(err)
			}

			ctx, cancel := context.WithTimeout(
				context.Background(),
				30*time.Second,
			)

			defer cancel()

			var env []string

			for _, entry := range os.Environ() {

				upper := strings.ToUpper(entry)

				if strings.HasPrefix(
					upper,
					elasticWindowsTreeRoleEnv+"=",
				) ||
					strings.HasPrefix(
						upper,
						elasticWindowsTreeDirEnv+"=",
					) {

					continue
				}

				env = append(env, entry)
			}

			env = append(
				env,
				elasticWindowsTreeRoleEnv+"=root",
				elasticWindowsTreeDirEnv+"="+dir,
			)

			process, err :=
				startSupervisedInferenceProcess(
					ctx,
					executable,
					dir,
					[]string{
						"-test.run=^TestElasticWindowsProcessTreeHelper$",
					},
					env,
					io.Discard,
				)

			if err != nil {
				t.Fatal(err)
			}

			defer process.Stop()

			var childPID uint64

			timer := time.NewTimer(
				10 * time.Second,
			)

			defer timer.Stop()

			ticker := time.NewTicker(
				20 * time.Millisecond,
			)

			defer ticker.Stop()

			for childPID == 0 {

				select {

				case <-timer.C:

					t.Fatal(
						"descendant process did not start",
					)

				case <-process.Done():

					_, err := process.Wait()

					t.Fatalf(
						"root exited prematurely: %v",
						err,
					)

				case <-ticker.C:

					data, err := os.ReadFile(
						filepath.Join(dir, "child.pid"),
					)

					if err == nil {

						childPID, _ =
							strconv.ParseUint(
								strings.TrimSpace(
									string(data),
								),
								10,
								32,
							)
					}
				}
			}

			child, err := windows.OpenProcess(
				windows.SYNCHRONIZE,
				false,
				uint32(childPID),
			)

			if err != nil {
				t.Fatal(err)
			}

			defer windows.CloseHandle(child)

			// Verify the descendant is alive before
			// exercising the cleanup path.
			event, err := windows.WaitForSingleObject(
				child, 0,
			)

			if err != nil ||
				event != uint32(windows.WAIT_TIMEOUT) {

				t.Fatalf(
					"descendant was not active: event=%d err=%v",
					event,
					err,
				)
			}

			switch mode {

			case "explicit-stop":

				process.Stop()

			case "context-cancel":

				cancel()

			case "natural-root-exit":

				if err := os.WriteFile(
					filepath.Join(dir, "release-root"),
					[]byte("stop"),
					0600,
				); err != nil {

					t.Fatal(err)
				}
			}

			select {

			case <-process.Done():

			case <-time.After(
				15 * time.Second,
			):

				t.Fatal("process supervisor did not finish")
			}

			if _, err := process.Wait(); err != nil {

				t.Fatalf(
					"cleanup was not confirmed: %v",
					err,
				)
			}

			// This independent OS handle verifies that
			// the actual descendant has terminated.
			event, err = windows.WaitForSingleObject(
				child,
				1000,
			)

			if err != nil ||
				event != windows.WAIT_OBJECT_0 {

				t.Fatalf(
					"descendant survived cleanup: event=%d err=%v",
					event,
					err,
				)
			}

			// Repeated stops must remain safe.
			process.Stop()

			if _, err := process.Wait(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
