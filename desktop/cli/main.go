//go:build windows

package main

import (
	"ai-cluster/ipc"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"
	"time"
)

func main() {
	log.SetFlags(0)
	log.SetPrefix("inferion-ipc-cli: ")
	master := flag.String("master", "", "Exact Worker master origin")
	channel := flag.String("channel", "dev", "Worker release channel")
	method := flag.String("method", "", "Read-only IPC method; omit for full snapshot")
	timeout := flag.Duration("timeout", 10*time.Second, "Total call timeout")
	flag.Parse()
	if *master == "" || *timeout <= 0 || (*method != "" && !ipc.ValidateMethod(*method)) {
		flag.Usage()
		os.Exit(2)
	}
	origin := strings.TrimRight(*master, "/")
	key, err := ipc.LoadSessionKey(origin, *channel)
	if err != nil {
		log.Fatalf("local IPC key unavailable: %v", err)
	}
	defer clear(key)
	name, err := ipc.PipeName(origin, *channel)
	if err != nil {
		log.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	conn, err := ipc.DialPipeContext(ctx, name)
	if err != nil {
		log.Fatalf("connect: %v", err)
	}
	client, err := ipc.NewClient(conn, key)
	clear(key)
	if err != nil {
		_ = conn.Close()
		log.Fatal(err)
	}
	defer client.Close()
	var result any
	if *method != "" {
		if err := client.Call(ctx, *method, nil, &result); err != nil {
			log.Fatal(err)
		}
	} else {
		var snapshot struct {
			Protocol   ipc.ProtocolInfo     `json:"protocol"`
			Version    ipc.WorkerVersion    `json:"version"`
			Status     ipc.WorkerStatus     `json:"status"`
			Connection ipc.ConnectionStatus `json:"connection"`
			Hardware   ipc.HardwareSnapshot `json:"hardware"`
		}
		calls := []struct {
			method string
			target any
		}{
			{ipc.MethodGetProtocolInfo, &snapshot.Protocol},
			{ipc.MethodGetWorkerVersion, &snapshot.Version},
			{ipc.MethodGetWorkerStatus, &snapshot.Status},
			{ipc.MethodGetConnectionStatus, &snapshot.Connection},
			{ipc.MethodGetHardwareSnapshot, &snapshot.Hardware},
		}
		for _, c := range calls {
			if err := client.Call(ctx, c.method, nil, c.target); err != nil {
				log.Fatalf("%s: %v", c.method, err)
			}
		}
		result = snapshot
	}
	raw, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(string(raw))
}
