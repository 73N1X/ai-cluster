//go:build windows && amd64

package main

import (
	"ai-cluster/ipc"
	"ai-cluster/telemetry/acquisition"
	"ai-cluster/telemetry/adl"
	"ai-cluster/telemetry/identity"
	"ai-cluster/telemetry/registry"

	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"time"
)

const amdMonitorChildArg = "--internal-amd-monitor-adl"

const amdMonitorRefresh = 15 * time.Second

type amdMonitorADLFrame struct {
	Bridge  identity.Bridge `json:"bridge"`
	Samples []adl.Snapshot  `json:"samples"`
}

func init() {

	if len(os.Args) == 3 &&
		os.Args[1] == amdMonitorChildArg {

		if err := runAMDMonitorADLChild(
			os.Args[2],
		); err != nil {

			fmt.Fprintln(os.Stderr, "[AMD-Monitor]", err)
			os.Exit(2)
		}

		os.Exit(0)
	}
}

// Native driver calls remain isolated from the
// main Worker process.
func runAMDMonitorADLChild(luid string) error {

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	if identity.CanonicalLUID(luid) == "" {
		return fmt.Errorf("invalid adapter LUID")
	}

	provider, err := adl.Open()

	if err != nil {
		return err
	}

	defer provider.Close()

	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 64), 256)

	encoder := json.NewEncoder(os.Stdout)

	for scanner.Scan() {

		if scanner.Text() != "sample" {
			return fmt.Errorf("unsupported request")
		}

		before, err := identity.ResolveWindowsBDF(luid)

		if err != nil {
			return err
		}

		groups := provider.Groups()

		if len(groups) != 1 ||
			groups[0].PCIBusID != before.BDF {

			return fmt.Errorf("ambiguous ADL topology")
		}

		samples := provider.Sample()

		after, err := identity.ResolveWindowsBDF(luid)

		if err != nil {
			return err
		}

		if before != after ||
			after.PhysicalCount != 1 {

			return fmt.Errorf(
				"physical identity changed during sampling",
			)
		}

		if len(samples) > 1 {
			return fmt.Errorf("ambiguous ADL sample")
		}

		for _, sample := range samples {

			if sample.PCIBusID != after.BDF ||
				sample.Source != "ADL" {

				return fmt.Errorf("ADL sample identity conflict")
			}
		}

		if err := encoder.Encode(
			amdMonitorADLFrame{
				Bridge:  after,
				Samples: samples,
			},
		); err != nil {

			return err
		}
	}

	return scanner.Err()
}

type amdMonitorBoundedOutput struct {
	bytes.Buffer
}

func (b *amdMonitorBoundedOutput) Write(
	data []byte,
) (int, error) {

	if len(data) > 1024*1024-b.Len() {
		return 0, fmt.Errorf("inventory response too large")
	}

	return b.Buffer.Write(data)
}

func readAMDMonitorDevice(
	ctx context.Context,
	executable string,
) (identity.VulkanDevice, error) {

	var result identity.VulkanDevice

	childCtx, cancel := context.WithTimeout(
		ctx, 10*time.Second,
	)

	defer cancel()

	command := exec.CommandContext(
		childCtx,
		executable,
		"--internal-vulkan-probe",
	)

	command.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000,
	}

	command.WaitDelay = 2 * time.Second

	var output amdMonitorBoundedOutput

	command.Stdout = &output

	if err := command.Run(); err != nil {
		return result, err
	}

	var inventory struct {
		Initialized bool                    `json:"initialized"`
		Devices     []identity.VulkanDevice `json:"devices"`
	}

	if err := json.Unmarshal(
		output.Bytes(), &inventory,
	); err != nil {

		return result, err
	}

	// Initial release intentionally retains the
	// validated single-physical-GPU restriction.
	if !inventory.Initialized ||
		len(inventory.Devices) != 1 {

		return result, fmt.Errorf(
			"single-GPU inventory required",
		)
	}

	result = inventory.Devices[0]

	if result.VendorID != 0x1002 ||
		result.NodeMask != 1 ||
		!result.LUIDValid ||
		identity.CanonicalLUID(result.LUID) == "" ||
		strings.TrimSpace(result.UUID) == "" {

		return result, fmt.Errorf(
			"unvalidated AMD physical identity",
		)
	}

	return result, nil
}

func publishAMDMonitor(
	cache *liveSensorCache,
	monitor *ipc.GPUMonitorSnapshot,
) {

	cache.mu.Lock()
	defer cache.mu.Unlock()

	cache.amdMonitor = monitor
}

func readAMDMonitorADLX(
	cache *liveSensorCache,
	now time.Time,
) []ipc.GPUSensors {

	cache.mu.RLock()
	defer cache.mu.RUnlock()

	var result []ipc.GPUSensors

	for _, sensor := range cache.gpus {

		if sensor.Source == "ADLX" &&
			sensorFresh(sensor.MeasuredAt, now) {

			result = append(result, sensor)
		}
	}

	return result
}

func reconcileAMDMonitor(
	device identity.VulkanDevice,
	modern []ipc.GPUSensors,
	frame amdMonitorADLFrame,
) (identity.Binding, error) {

	var empty identity.Binding

	if len(modern) != 1 ||
		len(frame.Samples) != 1 {

		return empty, fmt.Errorf(
			"both providers required for initial binding",
		)
	}

	sample := modern[0]

	bindings, err := identity.ReconcileAMD(
		[]identity.VulkanDevice{device},
		[]identity.ADLXDevice{
			{
				AdapterLUID: sample.AdapterLUID,
				LUIDValid: identity.CanonicalLUID(
					sample.AdapterLUID,
				) != "",
				PCIBusID: sample.PCIBusID,
			},
		},
		[]string{
			frame.Samples[0].PCIBusID,
		},
		[]identity.Bridge{
			frame.Bridge,
		},
	)

	if err != nil {
		return empty, err
	}

	if len(bindings) != 1 {
		return empty, fmt.Errorf("ambiguous binding")
	}

	return bindings[0], nil
}

func runAMDMonitorLoop(
	ctx context.Context,
	cache *liveSensorCache,
) {

	// Automatic fallback for supported AMD devices.
	// Explicit 0 disables it; explicit 1 forces diagnostics.
	// The single-device identity checks remain authoritative.
	mode := os.Getenv("INFERION_EXPERIMENTAL_AMD_MONITOR")

	if mode != "" && mode != "1" {
		return
	}

	executable, err := os.Executable()

	if err != nil {
		return
	}

	defer publishAMDMonitor(cache, nil)

	var provider *acquisition.Provider

	defer func() {

		if provider != nil {
			provider.Close()
		}
	}()

	var device identity.VulkanDevice
	var binding *identity.Binding

	var refreshAt time.Time
	var bridgeVerifiedAt time.Time

	reset := func() {

		publishAMDMonitor(cache, nil)

		if provider != nil {
			provider.Close()
			provider = nil
		}

		binding = nil
		bridgeVerifiedAt = time.Time{}
	}

	var retryAfter time.Time

	acquire := func() {

		// Do not start ADL for NVIDIA, Intel or AMD devices
		// whose primary provider already reports power.
		if mode != "1" {

			primary := readAMDMonitorADLX(
				cache, time.Now().UTC(),
			)

			if len(primary) != 1 ||
				primary[0].PowerW != nil {

				reset()
				return
			}

			if time.Now().Before(retryAfter) {
				return
			}
		}

		now := time.Now()

		if refreshAt.IsZero() ||
			now.Sub(refreshAt) >= amdMonitorRefresh {

			current, err := readAMDMonitorDevice(
				ctx, executable,
			)

			refreshAt = time.Now()

			if err != nil {

				reset()
				device = identity.VulkanDevice{}
				return
			}

			if current != device {

				reset()
				device = current
			}
		}

		if device.VendorID != 0x1002 {
			return
		}

		if provider == nil {

			provider = acquisition.NewProvider(
				executable,
				amdMonitorChildArg,
				device.LUID,
			)
		}

		var frame amdMonitorADLFrame

		_, sampleErr := provider.Sample(&frame)

		now = time.Now().UTC()

		modern := readAMDMonitorADLX(cache, now)

		if len(modern) > 1 {

			reset()
			return
		}

		for _, sample := range modern {

			if identity.CanonicalLUID(
				sample.AdapterLUID,
			) != identity.CanonicalLUID(
				device.LUID,
			) {

				reset()
				return
			}
		}

		if sampleErr != nil {

			if mode != "1" {
				reset()
				retryAfter = time.Now().Add(30 * time.Second)
				return
			}

			// Do not retain ADL readings after failure.
			// Short ADLX-only fallback is permitted
			// against a recently verified binding.
			frame.Samples = nil

		} else {

			if frame.Bridge.LUID !=
				identity.CanonicalLUID(device.LUID) ||
				frame.Bridge.PhysicalCount != 1 ||
				identity.CanonicalBDF(
					frame.Bridge.BDF,
				) == "" ||
				frame.Bridge.Source != "D3DKMT" {

				reset()
				return
			}

			if binding != nil &&
				binding.BDF != frame.Bridge.BDF {

				reset()
				return
			}

			bridgeVerifiedAt = now

			if len(modern) == 1 &&
				len(frame.Samples) == 1 {

				resolved, err := reconcileAMDMonitor(
					device, modern, frame,
				)

				if err != nil {

					reset()
					return
				}

				binding = &resolved
			}
		}

		if binding == nil ||
			bridgeVerifiedAt.IsZero() ||
			now.Sub(bridgeVerifiedAt) >
				registry.MaxSampleAge {

			publishAMDMonitor(cache, nil)
			return
		}

		snapshot, err := registry.MergeAMD(
			*binding,
			modern,
			frame.Samples,
			now,
		)

		if err != nil {

			publishAMDMonitor(cache, nil)
			return
		}

		publishAMDMonitor(cache, &snapshot)
	}

	for ctx.Err() == nil {

		acquire()

		timer := time.NewTimer(2 * time.Second)

		select {

		case <-ctx.Done():

			timer.Stop()
			return

		case <-timer.C:
		}
	}
}
