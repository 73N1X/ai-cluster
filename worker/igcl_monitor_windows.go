//go:build windows && amd64

package main

import (
	"ai-cluster/telemetry/acquisition"
	"ai-cluster/telemetry/igcl"

	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"time"
)

const igclProviderArgument = "--internal-igcl-provider"

func init() {

	if len(os.Args) != 2 ||
		os.Args[1] != igclProviderArgument {

		return
	}

	if err := runIGCLChild(); err != nil {

		fmt.Fprintln(os.Stderr, "[IGCL]", err)

		os.Exit(2)
	}

	os.Exit(0)
}

func runIGCLChild() error {

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	provider, err := igcl.Open()

	if err != nil {
		return err
	}

	defer provider.Close()

	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 64), 256)

	encoder := json.NewEncoder(os.Stdout)

	for scanner.Scan() {

		if scanner.Text() != "sample" {

			return fmt.Errorf(
				"unsupported IGCL request",
			)
		}

		samples, err := provider.Sample()

		if err != nil {
			return err
		}

		if err := encoder.Encode(samples); err != nil {
			return err
		}
	}

	return scanner.Err()
}

func runIGCLMonitorLoop(
	ctx context.Context,
	cache *liveSensorCache,
) {

	if os.Getenv(
		"INFERION_EXPERIMENTAL_IGCL_MONITOR",
	) != "1" {

		return
	}

	executable, err := os.Executable()

	if err != nil {
		return
	}

	provider := acquisition.NewProvider(
		executable,
		igclProviderArgument,
	)

	defer provider.Close()

	publish := func(records []igcl.Record) {

		cache.mu.Lock()
		defer cache.mu.Unlock()

		cache.igcl = records
	}

	defer publish(nil)

	for ctx.Err() == nil {

		var records []igcl.Record

		_, err := provider.Sample(&records)

		delay := 2 * time.Second

		if err != nil || len(records) > 1 {

			records = nil

			delay = 30 * time.Second
		}

		publish(records)

		timer := time.NewTimer(delay)

		select {

		case <-ctx.Done():

			timer.Stop()
			return

		case <-timer.C:
		}
	}
}
