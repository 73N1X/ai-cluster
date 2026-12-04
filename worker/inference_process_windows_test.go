//go:build windows

package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestInferenceProcessHelper(t *testing.T) {
	if os.Getenv(
		"AI_CLUSTER_PROCESS_TEST",
	) != "1" {
		return
	}

	fmt.Println("SUPERVISED_PROCESS_STARTED")

	time.Sleep(5 * time.Minute)
}

func TestWindowsInferenceSupervisor(t *testing.T) {
	executable, err := os.Executable()

	if err != nil {
		t.Fatal(err)
	}

	directory := filepath.Dir(executable)

	ctx, cancel := context.WithTimeout(
		context.Background(),
		20*time.Second,
	)

	defer cancel()

	output := newInferenceOutputBuffer(4096)

	environment := runtimeProbeEnvironment(
		directory,
	)

	environment = append(
		environment,
		"AI_CLUSTER_PROCESS_TEST=1",
	)

	process, err :=
		startSupervisedInferenceProcess(
			ctx,
			executable,
			directory,
			[]string{
				"-test.run=^TestInferenceProcessHelper$",
			},
			environment,
			output,
		)

	if err != nil {
		t.Fatal(err)
	}

	defer process.Stop()

	ready := false

	deadline := time.Now().Add(
		10 * time.Second,
	)

	for time.Now().Before(deadline) {
		text, _ := output.Snapshot()

		if strings.Contains(
			text,
			"SUPERVISED_PROCESS_STARTED",
		) {
			ready = true
			break
		}

		select {
		case <-process.Done():
			t.Fatal(
				"Process exited before readiness",
			)

		case <-time.After(
			100 * time.Millisecond,
		):
		}
	}

	if !ready {
		t.Fatal("Process startup not confirmed")
	}

	t.Log("Supervised process started:", process.PID)

	process.Stop()

	select {
	case <-process.Done():

	case <-time.After(10 * time.Second):
		t.Fatal(
			"Process survived job object closure",
		)
	}

	code, err := process.Wait()

	if err != nil {
		t.Fatal(err)
	}

	t.Log("Process terminated by job closure")
	t.Log("Exit code:", code)
}
