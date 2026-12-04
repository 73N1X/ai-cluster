//go:build windows && amd64

package main

import (
	"ai-cluster/ipc"
	"ai-cluster/telemetry/acquisition"
	"ai-cluster/telemetry/systemhw"

	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"time"
)

const systemHardwareArgument = "--internal-system-hardware-provider"

func init() {

	if len(os.Args) != 2 ||
		os.Args[1] != systemHardwareArgument {

		return
	}

	if err := runSystemHardwareChild(); err != nil {

		fmt.Fprintln(os.Stderr, "[SystemHardware]", err)

		os.Exit(2)
	}

	os.Exit(0)
}

func runSystemHardwareChild() error {

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	scanner := bufio.NewScanner(os.Stdin)

	scanner.Buffer(
		make([]byte, 64),
		256,
	)

	encoder := json.NewEncoder(os.Stdout)

	var cpuLoad systemhw.CPULoadProvider
	defer cpuLoad.Close()

	var storage *ipc.StorageHardwareSnapshot
	var lastStorageRefresh time.Time

	var inventory *ipc.FirmwareInventory
	var lastRefresh time.Time

	for scanner.Scan() {

		if scanner.Text() != "sample" {

			return fmt.Errorf(
				"unsupported system hardware request",
			)
		}

		now := time.Now().UTC()

		if lastRefresh.IsZero() ||
			now.Sub(lastRefresh) >= time.Minute {

			current, err := systemhw.ReadFirmwareInventory()

			lastRefresh = time.Now().UTC()

			if err != nil {

				inventory = nil

				fmt.Fprintln(
					os.Stderr,
					"[SMBIOS]",
					err,
				)

			} else {

				inventory = current
			}
		}

		cpu, err := systemhw.ReadCPUHardware()

		if err != nil {

			cpu = nil

			fmt.Fprintln(
				os.Stderr,
				"[CPU Hardware]",
				err,
			)
		}

		cpuLoad.Sample(cpu)

		if lastStorageRefresh.IsZero() ||
			time.Since(lastStorageRefresh) >= 30*time.Second {

			current, err := systemhw.ReadStorageHardware()

			lastStorageRefresh = time.Now()

			if err != nil {
				storage = nil
			} else {
				storage = current
			}
		}

		result := ipc.SystemHardwareSnapshot{
			Storage:    storage,
			MeasuredAt: time.Now().UTC().Format(time.RFC3339Nano),
			Inventory:  inventory,
			CPU:        cpu,
		}

		if err := encoder.Encode(result); err != nil {

			return err
		}
	}

	return scanner.Err()
}

func runSystemHardwareLoop(
	ctx context.Context,
	cache *liveSensorCache,
) {

	if os.Getenv(
		"INFERION_EXPERIMENTAL_SYSTEM_MONITOR",
	) != "1" {

		return
	}

	executable, err := os.Executable()

	if err != nil {

		return
	}

	provider := acquisition.NewProvider(
		executable,
		systemHardwareArgument,
	)

	defer provider.Close()

	publish := func(value *ipc.SystemHardwareSnapshot) {

		cache.mu.Lock()
		defer cache.mu.Unlock()

		cache.systemHardware = value
	}

	defer publish(nil)

	for ctx.Err() == nil {

		var snapshot ipc.SystemHardwareSnapshot

		_, err := provider.Sample(&snapshot)

		now := time.Now().UTC()
		delay := 3 * time.Second

		if err != nil ||
			!sensorFresh(snapshot.MeasuredAt, now) {

			publish(nil)

			delay = 30 * time.Second

		} else {

			if snapshot.CPU != nil &&
				!sensorFresh(snapshot.CPU.MeasuredAt, now) {

				snapshot.CPU = nil
			}

			if snapshot.Inventory != nil {

				measured, err := time.Parse(
					time.RFC3339Nano,
					snapshot.Inventory.MeasuredAt,
				)

				if err != nil ||
					measured.After(now) ||
					now.Sub(measured) > 90*time.Second {

					snapshot.Inventory = nil
				}
			}

			snapshot.Storage = freshSystemStorage(
				snapshot.Storage, now,
			)

			if snapshot.Inventory == nil &&
				snapshot.CPU == nil &&
				snapshot.Storage == nil {

				publish(nil)

			} else {

				publish(&snapshot)
			}
		}

		timer := time.NewTimer(delay)

		select {

		case <-ctx.Done():

			timer.Stop()
			return

		case <-timer.C:
		}
	}
}
