//go:build windows && amd64

package main

import (
	"ai-cluster/ipc"
	"ai-cluster/telemetry/adl"
	"ai-cluster/telemetry/identity"
	"ai-cluster/telemetry/registry"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

func queryWorker(
	executable string,
	mode string,
	output any,
) error {

	ctx, cancel := context.WithTimeout(
		context.Background(),
		15*time.Second,
	)

	defer cancel()

	command := exec.CommandContext(
		ctx, executable, mode,
	)

	command.WaitDelay = 2 * time.Second

	if mode == "--internal-live-gpu-provider" {
		command.Args = append(command.Args, "amd")
		command.Stdin = strings.NewReader("sample\n")
	}

	command.Stderr = os.Stderr

	raw, err := command.Output()

	if err != nil {
		return fmt.Errorf("%s: %w", mode, err)
	}

	if len(raw) > 1024*1024 {
		return fmt.Errorf("probe response too large")
	}

	return json.Unmarshal(raw, output)
}

func run() error {

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	if len(os.Args) != 2 {
		return fmt.Errorf(
			"usage: inferion-registry-probe.exe <diagnostic-worker.exe>",
		)
	}

	executable := os.Args[1]

	var vulkan struct {
		Initialized bool                    `json:"initialized"`
		Devices     []identity.VulkanDevice `json:"devices"`
	}

	if err := queryWorker(
		executable,
		"--internal-vulkan-probe",
		&vulkan,
	); err != nil {

		return err
	}

	if !vulkan.Initialized {
		return fmt.Errorf("Vulkan unavailable")
	}

	var amd struct {
		Provider string                `json:"provider"`
		Devices  []identity.ADLXDevice `json:"devices"`
	}

	if err := queryWorker(
		executable,
		"--internal-adlx-identity-probe",
		&amd,
	); err != nil {

		return err
	}

	if amd.Provider != "ADLX" {
		return fmt.Errorf("invalid ADLX response")
	}

	var bridges []identity.Bridge

	for _, device := range vulkan.Devices {

		if !device.LUIDValid {
			continue
		}

		bridge, err := identity.ResolveWindowsBDF(
			device.LUID,
		)

		if err != nil {

			fmt.Fprintf(
				os.Stderr,
				"[D3DKMT] %s: %v\n",
				device.UUID, err,
			)

			continue
		}

		bridges = append(bridges, bridge)
	}

	provider, err := adl.Open()

	if err != nil {
		return err
	}

	defer provider.Close()

	groups := provider.Groups()

	var addresses []string

	for _, group := range groups {
		addresses = append(
			addresses,
			group.PCIBusID,
		)
	}

	bindings, matchErr := identity.ReconcileAMD(
		vulkan.Devices,
		amd.Devices,
		addresses,
		bridges,
	)

	report := map[string]any{
		"vulkan":      vulkan.Devices,
		"adlx":        amd.Devices,
		"adl_groups":  groups,
		"d3dkmt":      bridges,
		"bindings":    bindings,
		"resolved":    matchErr == nil,
		"measured_at": time.Now().UTC(),
	}

	if matchErr != nil {
		report["error"] = matchErr.Error()
	}

	if matchErr == nil {

		var modern []ipc.GPUSensors

		sampleErr := queryWorker(
			executable,
			"--internal-live-gpu-provider",
			&modern,
		)

		if sampleErr != nil {
			report["adlx_sample_error"] = sampleErr.Error()
			modern = nil
		}

		legacy := provider.Sample()

		report["adlx_samples"] = modern
		report["adl_samples"] = legacy

		snapshots := make(
			[]registry.DeviceSnapshot,
			0, len(bindings),
		)

		now := time.Now().UTC()

		for _, binding := range bindings {

			// Recheck the bridge after acquisition.
			bridge, err := identity.ResolveWindowsBDF(
				binding.LUID,
			)

			if err != nil {
				matchErr = err
				break
			}

			if bridge.BDF != binding.BDF ||
				bridge.PhysicalCount != 1 {

				matchErr = fmt.Errorf(
					"adapter identity changed during acquisition",
				)
				break
			}

			snapshot, err := registry.MergeAMD(
				binding,
				modern,
				legacy,
				now,
			)

			if err != nil {
				matchErr = err
				break
			}

			snapshots = append(snapshots, snapshot)
		}

		if matchErr == nil {
			report["registry"] = snapshots
			report["registry_ok"] = true
		} else {
			report["registry_ok"] = false
			report["registry_error"] = matchErr.Error()
		}
	}

	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")

	if err := encoder.Encode(report); err != nil {
		return err
	}

	return matchErr
}

func main() {

	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
}
