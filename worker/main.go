package main

import (
	"ai-cluster/protocol"

	"context"
	"crypto/rand"
	"encoding/hex"

	"log"

	"os"
	"os/exec"

	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const Version = "0.8.18"

func nodeID() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		log.Fatal(err)
	}

	dir = filepath.Join(dir, "InferionStable")

	if err := os.MkdirAll(dir, 0700); err != nil {
		log.Fatal(err)
	}

	path := filepath.Join(dir, "node.id")

	if data, err := os.ReadFile(path); err == nil {
		if id := strings.TrimSpace(string(data)); id != "" {
			return id
		}
	}

	raw := make([]byte, 16)

	if _, err := rand.Read(raw); err != nil {
		log.Fatal(err)
	}

	id := hex.EncodeToString(raw)

	if err := os.WriteFile(path, []byte(id), 0600); err != nil {
		log.Fatal(err)
	}

	return id
}

func detectNVIDIAGPUs() []protocol.GPU {
	ctx, cancel := context.WithTimeout(
		context.Background(), 4*time.Second,
	)
	defer cancel()

	output, err := exec.CommandContext(
		ctx,
		"nvidia-smi",
		"--query-gpu=name,memory.total,memory.free,uuid,driver_version,compute_cap",
		"--format=csv,noheader,nounits",
	).Output()

	if err != nil {
		fallback, stop := context.WithTimeout(
			context.Background(), 4*time.Second,
		)
		defer stop()

		output, err = exec.CommandContext(
			fallback,
			"nvidia-smi",
			"--query-gpu=name,memory.total,memory.free",
			"--format=csv,noheader,nounits",
		).Output()
	}

	if err != nil {
		return nil
	}

	return parseNVIDIAGPUs(string(output))
}

func parseNVIDIAGPUs(output string) []protocol.GPU {
	gpus := make([]protocol.GPU, 0)

	for _, line := range strings.Split(
		strings.TrimSpace(output), "\\n",
	) {
		parts := strings.Split(line, ",")

		if len(parts) != 3 && len(parts) != 6 {
			continue
		}

		total, err1 := strconv.ParseUint(
			strings.TrimSpace(parts[1]), 10, 64,
		)

		free, err2 := strconv.ParseUint(
			strings.TrimSpace(parts[2]), 10, 64,
		)

		if err1 != nil || err2 != nil ||
			total == 0 || free > total {
			continue
		}

		gpu := protocol.GPU{
			Name:        strings.TrimSpace(parts[0]),
			Vendor:      "NVIDIA",
			Backend:     "CUDA",
			VRAMTotalMB: total,
			VRAMFreeMB:  free,
		}

		if len(parts) == 6 {
			gpu.UUID = strings.TrimSpace(parts[3])
			gpu.DriverVersion = strings.TrimSpace(parts[4])
			gpu.ComputeCapability = strings.TrimSpace(parts[5])
		}

		gpus = append(gpus, gpu)
	}

	return gpus
}

func detectGPUs() []protocol.GPU {
	gpus := detectNVIDIAGPUs()

	vulkanGPUs := detectVulkanGPUs(len(gpus) == 0)

	return append(gpus, vulkanGPUs...)
}
