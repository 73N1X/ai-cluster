package main

import (
	"ai-cluster/protocol"
	"context"
	"crypto/subtle"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"sync"
	"time"
)

const Version = "0.8.19-dev"
const NodeTimeout = 20 * time.Second

var (
	nodes = make(map[string]protocol.Node)
	mu    sync.RWMutex
	token string
)

func respond(w http.ResponseWriter, code int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(data)
}

func auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		expected := "Bearer " + token
		if subtle.ConstantTimeCompare(
			[]byte(r.Header.Get("Authorization")),
			[]byte(expected),
		) != 1 {
			respond(w, 401, map[string]string{
				"error": "unauthorized",
			})
			return
		}
		next(w, r)
	}
}

func decodeNode(w http.ResponseWriter, r *http.Request) (protocol.Node, bool) {
	var node protocol.Node

	r.Body = http.MaxBytesReader(w, r.Body, 65536)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(&node); err != nil {
		log.Printf("Node decode rejected: %v", err)
		respond(w, 400, map[string]string{"error": "invalid JSON"})
		return node, false
	}

	if decoder.Decode(new(any)) != io.EOF {
		log.Print("Node decode rejected: trailing JSON content")
		respond(w, 400, map[string]string{"error": "invalid JSON body"})
		return node, false
	}

	if node.ID == "" || node.Hostname == "" ||
		len(node.ID) > 128 || len(node.GPUs) > 32 {
		log.Print("Node decode rejected: invalid node metadata")

		respond(w, 400, map[string]string{"error": "invalid node"})
		return node, false
	}

	for _, gpu := range node.GPUs {
		if gpu.VRAMFreeMB > gpu.VRAMTotalMB ||
			gpu.VRAMTotalMB > 1048576 {
			log.Printf(
				"Node decode rejected: GPU memory total=%d free=%d",
				gpu.VRAMTotalMB,
				gpu.VRAMFreeMB,
			)

			respond(w, 400, map[string]string{"error": "invalid GPU memory"})
			return node, false
		}
	}

	return node, true
}

func register(w http.ResponseWriter, r *http.Request) {
	node, ok := decodeNode(w, r)
	if !ok {
		return
	}

	now := time.Now().UTC()
	node.Registered = now
	node.LastSeen = now

	mu.Lock()

	if old, exists := nodes[node.ID]; exists {
		node.Registered = old.Registered
	} else if len(nodes) >= 100 {
		mu.Unlock()
		respond(w, 503, map[string]string{"error": "node limit reached"})
		return
	}

	nodes[node.ID] = node
	mu.Unlock()

	log.Printf("Node registered: %s (%s)", node.ID, node.Hostname)

	respond(w, 200, map[string]any{
		"status":            "registered",
		"heartbeat_seconds": 5,
		"timeout_seconds":   20,
	})
}

func heartbeat(w http.ResponseWriter, r *http.Request) {
	node, ok := decodeNode(w, r)
	if !ok {
		return
	}

	mu.Lock()
	old, exists := nodes[node.ID]

	if !exists {
		mu.Unlock()
		respond(w, 404, map[string]string{
			"error": "node not registered",
		})
		return
	}

	node.Registered = old.Registered
	node.LastSeen = time.Now().UTC()
	nodes[node.ID] = node
	mu.Unlock()

	respond(w, 200, map[string]string{
		"status": "ok",
	})
}

func listNodes(w http.ResponseWriter, r *http.Request) {
	mu.RLock()
	result := make([]protocol.Node, 0, len(nodes))

	for _, node := range nodes {
		result = append(result, node)
	}

	mu.RUnlock()
	respond(w, 200, result)
}

func clusterStatus(w http.ResponseWriter, r *http.Request) {
	status := protocol.ClusterStatus{
		Version:   Version,
		Inference: false,
	}

	mu.RLock()
	defer mu.RUnlock()

	status.TotalNodes = len(nodes)

	for _, node := range nodes {
		if time.Since(node.LastSeen) > NodeTimeout {
			status.OfflineNodes++
			continue
		}

		status.OnlineNodes++

		if !node.Available {
			continue
		}

		for _, gpu := range node.GPUs {
			status.TotalGPUs++
			status.VRAMTotalMB += gpu.VRAMTotalMB
			status.VRAMFreeMB += gpu.VRAMFreeMB
		}
	}

	respond(w, 200, status)
}

func main() {
	token = os.Getenv("CLUSTER_TOKEN")

	if len(token) < 32 {
		log.Fatal("CLUSTER_TOKEN missing or too short")
	}

	bind := os.Getenv("CLUSTER_BIND")
	if bind == "" {
		bind = "127.0.0.1:8090"
	}

	if err := initStorage(); err != nil {
		log.Fatal(err)
	}

	defer db.Close()

	if err := initJobStorage(); err != nil {
		log.Fatal(err)
	}

	if err := initMasterRuntimeCatalog(); err != nil {
		log.Fatal(err)
	}

	if err := initMasterModelCatalog(); err != nil {
		log.Fatal(err)
	}

	if err := initMasterMemoryCatalog(); err != nil {
		log.Fatal(err)
	}

	mux := http.NewServeMux()

	if err := initNetworkAPI(mux); err != nil {
		log.Fatal(err)
	}

	if err := initDashboard(mux); err != nil {
		log.Fatal(err)
	}

	mux.HandleFunc(
		"GET /v1/models",
		openAIAuth(listOpenAIModels),
	)

	mux.HandleFunc(
		"POST /v1/chat/completions",
		openAIAuth(openAIConcurrencyGuard(openAIChatCompletions)),
	)

	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		respond(w, 200, map[string]any{
			"status":    "online",
			"version":   Version,
			"role":      "control-plane",
			"inference": false,
		})
	})

	mux.HandleFunc("POST /api/v1/admin/invitations", auth(createInvitation))

	mux.HandleFunc("POST /api/v1/admin/jobs/benchmark", auth(createBenchmarkJob))
	mux.HandleFunc("GET /api/v1/admin/jobs", auth(listJobs))
	mux.HandleFunc("POST /api/v1/admin/jobs/runtime", auth(createRuntimeJob))
	mux.HandleFunc("POST /api/v1/admin/jobs/inference", auth(createInferenceJob))
	mux.HandleFunc(
		"POST /api/v1/admin/jobs/distributed-inference",
		auth(createDistributedInferenceJob),
	)

	mux.HandleFunc("POST /api/v1/admin/nodes/revoke", auth(revokeNode))
	mux.HandleFunc("POST /api/v1/nodes/enroll", enrollNode)
	mux.HandleFunc("POST /api/v1/nodes/heartbeat", authenticatedHeartbeat)
	mux.HandleFunc("POST /api/v1/nodes/jobs/result", submitJobResult)
	mux.HandleFunc(
		"POST /api/v1/nodes/jobs/distributed-control",
		controlDistributedInference,
	)

	mux.HandleFunc("GET /api/v1/nodes/control", serveWorkerControl)

	mux.HandleFunc("GET /api/v1/nodes", auth(persistentListNodes))
	mux.HandleFunc("GET /api/v1/cluster/status", auth(persistentClusterStatus))

	server := &http.Server{
		Addr:              bind,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16384,
	}

	log.Printf("AI Cluster Master v%s", Version)
	log.Printf("Listening on %s", bind)
	log.Print("Local inference: DISABLED (control plane only)")
	log.Printf(
		"Remote inference jobs enabled: %t",
		os.Getenv("CLUSTER_INFERENCE_JOBS") == "1",
	)

	schedulerCtx, stopScheduler :=
		context.WithCancel(context.Background())

	defer stopScheduler()

	go runProvisioningScheduler(schedulerCtx)
	go runControlManifestWatcher(schedulerCtx)

	log.Fatal(server.ListenAndServe())
}
