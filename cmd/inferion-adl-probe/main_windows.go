//go:build windows && amd64

package main

import (
	"ai-cluster/telemetry/adl"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"time"
)

func run() int {

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	provider, err := adl.Open()

	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}

	defer provider.Close()

	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")

	if err := encoder.Encode(map[string]any{
		"adapters":   provider.Adapters(),
		"pci_groups": provider.Groups(),
	}); err != nil {
		return 3
	}

	successful := 0

	for i := 0; i < 3; i++ {

		samples := provider.Sample()

		if len(samples) > 0 {
			successful++
		}

		if err := encoder.Encode(map[string]any{
			"sample":  i + 1,
			"devices": samples,
		}); err != nil {
			return 4
		}

		if i < 2 {
			time.Sleep(2 * time.Second)
		}
	}

	if successful != 3 {
		return 5
	}

	return 0
}

func main() {
	os.Exit(run())
}
