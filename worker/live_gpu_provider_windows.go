//go:build windows && amd64

package main

import (
	"ai-cluster/ipc"
	"ai-cluster/telemetry/nvapi"
	"bufio"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"runtime"
	"syscall"
	"time"
)

const gpuProviderInterval = 2 * time.Second

func runProviderChild(provider string) int {

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	var sample func() []ipc.GPUSensors

	switch provider {

	case "amd":

		amd := openADLXProvider()

		if amd == nil {
			return 2
		}

		defer amd.close()

		sample = amd.sample

	case "nvapi":

		provider, err := nvapi.Open()

		if err != nil {
			return 2
		}

		defer provider.Close()

		sample = provider.Sample

	case "nvidia":

		nvidia := openNVMLSensorProvider()

		if nvidia == nil {
			return 2
		}

		defer nvidia.close()

		sample = nvidia.sample

	default:
		return 2
	}

	encoder := json.NewEncoder(os.Stdout)

	// The parent requests each sample through stdin.
	// Closing stdin also terminates an idle child.
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 64), 256)

	for scanner.Scan() {

		if scanner.Text() != "sample" {
			return 2
		}

		if err := encoder.Encode(sample()); err != nil {
			return 1
		}
	}

	return 0
}

func init() {

	if len(os.Args) == 3 &&
		os.Args[1] == "--internal-live-gpu-provider" {

		os.Exit(runProviderChild(os.Args[2]))
	}
}

func publishProviderSensors(
	cache *liveSensorCache,
	provider string,
	sensors []ipc.GPUSensors,
) {

	if provider == "nvapi" {

		cache.mu.Lock()
		defer cache.mu.Unlock()

		cache.nvapi = nil

		for _, sample := range sensors {

			if sample.Source == "NVAPI" {

				cache.nvapi = append(
					cache.nvapi,
					sample,
				)
			}
		}

		return
	}

	source := "NVML"

	if provider == "amd" {
		source = "ADLX"
	}

	cache.mu.Lock()
	defer cache.mu.Unlock()

	merged := make(
		[]ipc.GPUSensors,
		0,
		len(cache.gpus)+len(sensors),
	)

	for _, previous := range cache.gpus {

		if previous.Source != source {
			merged = append(merged, previous)
		}
	}

	for _, sensor := range sensors {

		if sensor.Source == source {
			merged = append(merged, sensor)
		}
	}

	cache.gpus = merged
}

func runProviderSession(
	ctx context.Context,
	cache *liveSensorCache,
	provider string,
) {

	exe, err := os.Executable()

	if err != nil {
		return
	}

	childCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	cmd := exec.CommandContext(
		childCtx,
		exe,
		"--internal-live-gpu-provider",
		provider,
	)

	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000,
	}

	stdin, err := cmd.StdinPipe()

	if err != nil {
		return
	}

	defer stdin.Close()

	stdout, err := cmd.StdoutPipe()

	if err != nil {
		return
	}

	if err := cmd.Start(); err != nil {
		return
	}

	responses := make(chan []ipc.GPUSensors)

	readerDone := make(chan struct{})

	go func() {

		defer close(readerDone)
		defer close(responses)

		scanner := bufio.NewScanner(stdout)

		scanner.Buffer(
			make([]byte, 4096),
			262144,
		)

		for scanner.Scan() {

			var sensors []ipc.GPUSensors

			if err := json.Unmarshal(
				scanner.Bytes(),
				&sensors,
			); err != nil || len(sensors) > 64 {

				return
			}

			select {

			case responses <- sensors:

			case <-childCtx.Done():
				return
			}
		}
	}()

	defer func() {
		cancel()
		_ = stdin.Close()
		_ = cmd.Wait()
		<-readerDone
	}()

	for childCtx.Err() == nil {

		if _, err := stdin.Write(
			[]byte("sample\n"),
		); err != nil {

			return
		}

		watchdog := time.NewTimer(
			8 * time.Second,
		)

		select {

		case <-childCtx.Done():

			watchdog.Stop()
			return

		case <-watchdog.C:

			return

		case sensors, ok := <-responses:

			watchdog.Stop()

			if !ok {
				return
			}

			publishProviderSensors(
				cache,
				provider,
				sensors,
			)
		}

		timer := time.NewTimer(
			gpuProviderInterval,
		)

		select {

		case <-childCtx.Done():

			timer.Stop()
			return

		case <-timer.C:
		}
	}
}

func superviseGPUProvider(
	ctx context.Context,
	cache *liveSensorCache,
	provider string,
) {

	for ctx.Err() == nil {

		runProviderSession(
			ctx,
			cache,
			provider,
		)

		publishProviderSensors(
			cache,
			provider,
			nil,
		)

		// Prevent rapid restart loops on machines
		// without a particular manufacturer's driver.
		timer := time.NewTimer(
			30 * time.Second,
		)

		select {

		case <-ctx.Done():

			timer.Stop()
			return

		case <-timer.C:
		}
	}
}
