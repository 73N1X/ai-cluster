package main

import (
	"ai-cluster/protocol"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const Version = "0.2.0"

var client = &http.Client{
	Timeout: 10 * time.Second,
}

func nodeID() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		log.Fatal(err)
	}

	dir = filepath.Join(dir, "AICluster")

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
	gpus := make([]protocol.GPU, 0)

	ctx, cancel := context.WithTimeout(
		context.Background(), 4*time.Second,
	)
	defer cancel()

	cmd := exec.CommandContext(ctx,
		"nvidia-smi",
		"--query-gpu=name,memory.total,memory.free",
		"--format=csv,noheader,nounits",
	)

	output, err := cmd.Output()

	if err != nil {
		return gpus
	}

	for _, line := range strings.Split(
		strings.TrimSpace(string(output)), "\n",
	) {
		parts := strings.Split(line, ",")

		if len(parts) != 3 {
			continue
		}

		total, err1 := strconv.ParseUint(
			strings.TrimSpace(parts[1]), 10, 64,
		)

		free, err2 := strconv.ParseUint(
			strings.TrimSpace(parts[2]), 10, 64,
		)

		if err1 != nil || err2 != nil || free > total {
			continue
		}

		gpus = append(gpus, protocol.GPU{
			Name:        strings.TrimSpace(parts[0]),
			Vendor:      "NVIDIA",
			Backend:     "CUDA",
			VRAMTotalMB: total,
			VRAMFreeMB:  free,
		})
	}

	return gpus
}

func send(master, token, endpoint string, node protocol.Node) error {
	data, err := json.Marshal(node)
	if err != nil {
		return err
	}

	req, err := http.NewRequest(
		http.MethodPost,
		strings.TrimRight(master, "/")+endpoint,
		bytes.NewReader(data),
	)

	if err != nil {
		return err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("master returned HTTP %d", resp.StatusCode)
	}

	return nil
}

func main() {
	master := flag.String(
		"master",
		"http://127.0.0.1:8090",
		"Master API address",
	)

	flag.Parse()

	token := os.Getenv("CLUSTER_TOKEN")

	if len(token) < 32 {
		log.Fatal("CLUSTER_TOKEN missing or too short")
	}

	hostname, err := os.Hostname()
	if err != nil {
		log.Fatal(err)
	}

	node := protocol.Node{
		ID:       nodeID(),
		Hostname: hostname,
		OS:       runtime.GOOS,
		Arch:     runtime.GOARCH,
		Version:  Version,
	}

	node.GPUs = detectGPUs()
	node.Available = len(node.GPUs) > 0

	log.Printf("AI Cluster Worker v%s", Version)
	log.Printf("Node ID: %s", node.ID)
	log.Printf("Hostname: %s", hostname)
	log.Printf("Master: %s", *master)

	for _, gpu := range node.GPUs {
		log.Printf(
			"GPU: %s | VRAM: %d/%d MiB free",
			gpu.Name,
			gpu.VRAMFreeMB,
			gpu.VRAMTotalMB,
		)
	}

	if len(node.GPUs) == 0 {
		log.Print("No supported GPU detected")
	}

	ctx, stop := signal.NotifyContext(
		context.Background(), os.Interrupt,
	)
	defer stop()

	registered := false

	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()

	for {
		node.GPUs = detectGPUs()
		node.Available = len(node.GPUs) > 0

		endpoint := "/api/v1/nodes/heartbeat"

		if !registered {
			endpoint = "/api/v1/nodes/register"
		}

		err := send(*master, token, endpoint, node)

		if err != nil {
			log.Printf("Connection error: %v", err)
			registered = false
		} else {
			if !registered {
				log.Print("Successfully registered with Master")
			}
			registered = true
		}

		select {
		case <-ctx.Done():
			node.Available = false

			if registered {
				_ = send(
					*master, token,
					"/api/v1/nodes/heartbeat", node,
				)
			}

			log.Print("Worker stopped")
			return

		case <-ticker.C:
		}
	}
}

func detectGPUs() []protocol.GPU {
	gpus := detectNVIDIAGPUs()

	vulkanGPUs := detectVulkanGPUs(len(gpus) == 0)

	return append(gpus, vulkanGPUs...)
}
