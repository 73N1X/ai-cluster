//go:build windows && amd64

package main

import (
	"ai-cluster/ipc"
	"ai-cluster/telemetry/acquisition"
	"ai-cluster/telemetry/adl"
	"ai-cluster/telemetry/identity"
	"ai-cluster/telemetry/registry"

	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const sampleInterval = 2 * time.Second

type inventory struct {
	Resolved bool               `json:"resolved"`
	Bindings []identity.Binding `json:"bindings"`
}

func readInventory(
	resolver string,
	worker string,
) (inventory, error) {

	var result inventory

	ctx, cancel := context.WithTimeout(
		context.Background(),
		30*time.Second,
	)

	defer cancel()

	command := exec.CommandContext(
		ctx, resolver, worker,
	)

	command.Stderr = os.Stderr
	command.WaitDelay = 2 * time.Second

	raw, err := command.Output()

	if err != nil {
		return result, err
	}

	if len(raw) > 1024*1024 {
		return result, fmt.Errorf("inventory response too large")
	}

	if err := json.Unmarshal(raw, &result); err != nil {
		return result, err
	}

	// R1 intentionally targets the validated
	// single-physical-GPU AMD laboratory.
	if !result.Resolved || len(result.Bindings) != 1 {

		return result, fmt.Errorf(
			"single-GPU identity reconciliation required",
		)
	}

	return result, nil
}

func verifyBridge(binding identity.Binding) error {

	bridge, err := identity.ResolveWindowsBDF(
		binding.LUID,
	)

	if err != nil {
		return err
	}

	if bridge.PhysicalCount != 1 ||
		bridge.BDF != binding.BDF ||
		bridge.LUID != binding.LUID {

		return fmt.Errorf(
			"physical adapter identity changed",
		)
	}

	return nil
}

func validateSamples(
	binding identity.Binding,
	modern []ipc.GPUSensors,
	legacy []adl.Snapshot,
) error {

	if len(modern) > 1 || len(legacy) > 1 {

		return fmt.Errorf(
			"unexpected physical GPU count",
		)
	}

	for _, sample := range modern {

		if sample.Source != "ADLX" ||
			identity.CanonicalLUID(
				sample.AdapterLUID,
			) != binding.LUID {

			return fmt.Errorf(
				"ADLX identity changed",
			)
		}

		if sample.UUID != "" &&
			!strings.EqualFold(
				sample.UUID, binding.UUID,
			) {

			return fmt.Errorf("ADLX UUID conflict")
		}

		if sample.PCIBusID != "" &&
			identity.CanonicalBDF(
				sample.PCIBusID,
			) != binding.BDF {

			return fmt.Errorf("ADLX PCI conflict")
		}
	}

	for _, sample := range legacy {

		if sample.Source != "ADL" ||
			identity.CanonicalBDF(
				sample.PCIBusID,
			) != binding.BDF {

			return fmt.Errorf(
				"ADL identity changed",
			)
		}
	}

	return nil
}

func run() error {

	if len(os.Args) != 4 {

		return fmt.Errorf(
			"usage: continuous.exe <worker.exe> <identity.exe> <samples>",
		)
	}

	worker := os.Args[1]
	resolver := os.Args[2]

	count, err := strconv.Atoi(os.Args[3])

	if err != nil || count < 1 || count > 1800 {
		return fmt.Errorf("invalid sample count")
	}

	initial, err := readInventory(
		resolver, worker,
	)

	if err != nil {
		return err
	}

	binding := initial.Bindings[0]

	self, err := os.Executable()

	if err != nil {
		return err
	}

	modernProvider := acquisition.NewProvider(
		worker,
		"--internal-live-gpu-provider",
		"amd",
	)

	legacyProvider := acquisition.NewProvider(
		self,
		"--adl-child",
	)

	defer modernProvider.Close()
	defer legacyProvider.Close()

	encoder := json.NewEncoder(os.Stdout)

	if err := encoder.Encode(map[string]any{
		"type":                "start",
		"identity":            binding,
		"sample_count":        count,
		"interval_ms":         sampleInterval.Milliseconds(),
		"provider_timeout_ms": acquisition.ProviderTimeout.Milliseconds(),
		"started_at":          time.Now().UTC(),
	}); err != nil {
		return err
	}

	successful := 0
	dual := 0
	degraded := 0
	unavailable := 0

	started := time.Now()

	for i := 0; i < count; i++ {

		cycleStart := time.Now()

		if err := verifyBridge(binding); err != nil {
			return err
		}

		var modern []ipc.GPUSensors
		var legacy []adl.Snapshot

		modernDuration, modernErr :=
			modernProvider.Sample(&modern)

		if modernErr != nil {
			modern = nil
		}

		legacyDuration, legacyErr :=
			legacyProvider.Sample(&legacy)

		if legacyErr != nil {
			legacy = nil
		}

		if err := verifyBridge(binding); err != nil {
			return err
		}

		if err := validateSamples(
			binding, modern, legacy,
		); err != nil {

			return err
		}

		now := time.Now().UTC()

		frame := map[string]any{
			"type":        "sample",
			"sequence":    i + 1,
			"measured_at": now,
			"adlx_ms": float64(
				modernDuration.Microseconds(),
			) / 1000,
			"adl_ms": float64(
				legacyDuration.Microseconds(),
			) / 1000,
			"adlx_records": len(modern),
			"adl_records":  len(legacy),
			"adlx_starts":  modernProvider.Starts(),
			"adl_starts":   legacyProvider.Starts(),
		}

		if modernErr != nil {
			frame["adlx_error"] = modernErr.Error()
		}

		if legacyErr != nil {
			frame["adl_error"] = legacyErr.Error()
		}

		if len(modern) == 0 && len(legacy) == 0 {

			unavailable++
			frame["status"] = "unavailable"

		} else {

			snapshot, err := registry.MergeAMD(
				binding, modern, legacy, now,
			)

			if err != nil {
				return err
			}

			successful++

			frame["registry"] = snapshot

			frame["sensor_count"] = len(
				snapshot.Sensors,
			)

			if len(snapshot.Sources) == 2 {

				dual++
				frame["status"] = "dual"

			} else {

				degraded++
				frame["status"] = "degraded"
			}
		}

		var memory runtime.MemStats

		runtime.ReadMemStats(&memory)

		frame["go_heap_bytes"] = memory.HeapAlloc
		frame["goroutines"] = runtime.NumGoroutine()
		frame["cycle_ms"] = float64(
			time.Since(cycleStart).Microseconds(),
		) / 1000

		if err := encoder.Encode(frame); err != nil {
			return err
		}

		if i+1 < count {

			remaining := time.Until(
				cycleStart.Add(sampleInterval),
			)

			if remaining > 0 {
				time.Sleep(remaining)
			}
		}
	}

	modernProvider.Close()
	legacyProvider.Close()

	final, err := readInventory(
		resolver, worker,
	)

	if err != nil {
		return err
	}

	if !reflect.DeepEqual(
		initial.Bindings,
		final.Bindings,
	) {

		return fmt.Errorf(
			"inventory changed during experiment",
		)
	}

	if err := encoder.Encode(map[string]any{
		"type":                    "summary",
		"requested_samples":       count,
		"successful_samples":      successful,
		"dual_samples":            dual,
		"degraded_samples":        degraded,
		"unavailable_samples":     unavailable,
		"adlx_session_starts":     modernProvider.Starts(),
		"adl_session_starts":      legacyProvider.Starts(),
		"adlx_failures":           modernProvider.Failures(),
		"adl_failures":            legacyProvider.Failures(),
		"duration_seconds":        time.Since(started).Seconds(),
		"final_identity_verified": true,
	}); err != nil {
		return err
	}

	if successful != count {

		return fmt.Errorf(
			"incomplete continuous acquisition: %d/%d",
			successful, count,
		)
	}

	return nil
}

func main() {

	var err error

	if len(os.Args) == 2 &&
		os.Args[1] == "--adl-child" {

		err = acquisition.RunADLChild()

	} else {

		err = run()
	}

	if err != nil {

		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
}
