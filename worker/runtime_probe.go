package main

import (
	"ai-cluster/protocol"
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

const runtimeProbeTimeout = 60 * time.Second
const runtimeProbeOutputLimit = 64 * 1024

type RuntimeProbeResult struct {
	Ready      bool
	Devices    []string
	Output     string
	DurationMS int64
}

type runtimeProbeBuffer struct {
	buffer    bytes.Buffer
	limit     int
	truncated bool
}

func (b *runtimeProbeBuffer) Write(
	data []byte,
) (int, error) {
	remaining := b.limit - b.buffer.Len()

	if remaining > 0 {
		n := len(data)

		if n > remaining {
			n = remaining
		}

		b.buffer.Write(data[:n])
	}

	if len(data) > remaining {
		b.truncated = true
	}

	return len(data), nil
}

var runtimeCUDADevicePattern = regexp.MustCompile(
	`(?m)^[ \t]*(CUDA[0-9]+):[ \t]+([^\r\n]+)`,
)

func parseRuntimeCUDADevices(
	output string,
) []string {
	matches := runtimeCUDADevicePattern.
		FindAllStringSubmatch(output, -1)

	devices := make([]string, 0)
	seen := make(map[string]bool)

	for _, match := range matches {
		if seen[match[1]] {
			continue
		}

		seen[match[1]] = true

		devices = append(
			devices,
			match[1]+": "+strings.TrimSpace(match[2]),
		)
	}

	return devices
}

var runtimeVulkanDevicePattern = regexp.MustCompile(
	`(?m)^[ \t]*(Vulkan[0-9]+):[ \t]+([^\r\n]+)`,
)

func parseRuntimeVulkanDevices(output string) []string {

	matches := runtimeVulkanDevicePattern.
		FindAllStringSubmatch(output, -1)

	devices := make([]string, 0)
	seen := make(map[string]bool)

	for _, match := range matches {

		if seen[match[1]] {
			continue
		}

		seen[match[1]] = true

		devices = append(
			devices,
			match[1]+": "+strings.TrimSpace(match[2]),
		)
	}

	return devices
}

func parseRuntimeBackendDevices(
	backend string,
	output string,
) []string {

	switch backend {
	case "CUDA":
		return parseRuntimeCUDADevices(output)

	case "Vulkan":
		return parseRuntimeVulkanDevices(output)

	default:
		return nil
	}
}

func runtimeProbeEnvironment(
	directory string,
) []string {
	env := make([]string, 0)

	for _, key := range []string{
		"SystemRoot",
		"SystemDrive",
		"WINDIR",
		"TEMP",
		"TMP",
		"USERPROFILE",
		"APPDATA",
		"LOCALAPPDATA",
		"ProgramData",
		"ProgramFiles",
		"ProgramFiles(x86)",
	} {
		if value, exists := os.LookupEnv(key); exists {
			env = append(env, key+"="+value)
		}
	}

	systemRoot := os.Getenv("SystemRoot")

	path := directory

	if systemRoot != "" {
		path += string(os.PathListSeparator) +
			filepath.Join(systemRoot, "System32")
	}

	env = append(env, "PATH="+path)

	return env
}

func probeInstalledRuntime(
	ctx context.Context,
	directory string,
	distribution *protocol.RuntimeDistribution,
) (RuntimeProbeResult, error) {
	var result RuntimeProbeResult

	if runtime.GOOS != "windows" ||
		runtime.GOARCH != "amd64" {
		return result, fmt.Errorf(
			"unsupported runtime execution platform",
		)
	}

	if err := validateRuntimeDistribution(
		distribution,
	); err != nil {
		return result, err
	}

	if err := verifyInstalledRuntime(
		ctx,
		directory,
		distribution,
	); err != nil {
		return result, err
	}

	directory, err := filepath.Abs(directory)

	if err != nil {
		return result, err
	}

	executable := filepath.Join(
		directory,
		distribution.Executables["cli"],
	)

	ctx, cancel := context.WithTimeout(
		ctx,
		runtimeProbeTimeout,
	)

	defer cancel()

	cmd := exec.CommandContext(
		ctx,
		executable,
		"--list-devices",
	)

	cmd.Dir = directory
	cmd.Env = runtimeProbeEnvironment(directory)
	cmd.WaitDelay = 2 * time.Second

	configureProbeProcess(cmd)

	output := &runtimeProbeBuffer{
		limit: runtimeProbeOutputLimit,
	}

	cmd.Stdout = output
	cmd.Stderr = output

	started := time.Now()

	err = cmd.Run()

	result.DurationMS = time.Since(started).
		Milliseconds()

	result.Output = output.buffer.String()

	if ctx.Err() != nil {
		return result, fmt.Errorf(
			"runtime probe interrupted: %w",
			ctx.Err(),
		)
	}

	if err != nil {
		return result, fmt.Errorf(
			"runtime probe execution failed: %w",
			err,
		)
	}

	if output.truncated {
		return result, fmt.Errorf(
			"runtime probe output exceeded limit",
		)
	}

	result.Devices = parseRuntimeBackendDevices(
		distribution.Backend,
		result.Output,
	)

	if len(result.Devices) == 0 {
		return result, fmt.Errorf(
			"llama.cpp detected no %s devices",
			distribution.Backend,
		)
	}

	result.Ready = true

	return result, nil
}
