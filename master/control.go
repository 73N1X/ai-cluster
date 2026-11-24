package main

import (
	"ai-cluster/protocol"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

var controlLatest atomic.Pointer[protocol.ControlEvent]

var controlSessions = struct {
	sync.Mutex
	nodes map[string]bool
}{
	nodes: make(map[string]bool),
}

func readControlManifest() (*protocol.ControlEvent, error) {
	file, err := os.Open(
		"releases/updates/dev/windows/amd64/manifest.json",
	)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, 65537))
	if err != nil {
		return nil, err
	}
	if len(data) > 65536 {
		return nil, io.ErrShortBuffer
	}

	var envelope struct {
		Payload string `json:"payload"`
	}

	if err := json.Unmarshal(data, &envelope); err != nil {
		return nil, err
	}

	payload, err := base64.StdEncoding.DecodeString(
		envelope.Payload,
	)
	if err != nil {
		return nil, err
	}

	var manifest struct {
		Schema   int    `json:"schema"`
		Channel  string `json:"channel"`
		Version  string `json:"version"`
		Sequence uint64 `json:"sequence"`
		OS       string `json:"os"`
		Arch     string `json:"arch"`
	}

	if err := json.Unmarshal(payload, &manifest); err != nil {
		return nil, err
	}

	if manifest.Schema != 1 ||
		manifest.Channel != "dev" ||
		manifest.Sequence == 0 ||
		manifest.Version == "" ||
		len(manifest.Version) > 64 ||
		manifest.OS != "windows" ||
		manifest.Arch != "amd64" {
		return nil, nil
	}

	return &protocol.ControlEvent{
		Type:     protocol.ControlUpdateAvailable,
		Channel:  manifest.Channel,
		Sequence: manifest.Sequence,
		Version:  manifest.Version,
	}, nil
}

func runControlManifestWatcher(ctx context.Context) {
	if os.Getenv("CLUSTER_CHANNEL") != "dev" {
		return
	}

	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	for {
		event, err := readControlManifest()

		if err == nil && event != nil {
			previous := controlLatest.Load()

			if previous == nil ||
				event.Sequence > previous.Sequence {
				controlLatest.Store(event)

				log.Printf(
					"Control release available: %s sequence=%d",
					event.Version,
					event.Sequence,
				)
			}
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func controlAuthorized(
	ctx context.Context,
	id, credential string,
) bool {
	if !telemetryNodeID.MatchString(id) ||
		len(credential) != 64 {
		return false
	}

	var exists int

	err := db.QueryRowContext(ctx, `
        SELECT 1 FROM nodes
        WHERE id = ?
        AND credential_hash = ?
        AND revoked = 0
    `, id, hashSecret(credential)).Scan(&exists)

	return err == nil && exists == 1
}

func serveWorkerControl(
	w http.ResponseWriter,
	r *http.Request,
) {
	if os.Getenv("CLUSTER_CHANNEL") != "dev" {
		apiError(w, 404, "control channel unavailable")
		return
	}

	id := r.Header.Get("X-Cluster-Node-ID")
	credential := bearerToken(r)

	if !controlAuthorized(r.Context(), id, credential) {
		apiError(w, 401, "invalid worker credential")
		return
	}

	controlSessions.Lock()

	if controlSessions.nodes[id] ||
		len(controlSessions.nodes) >= 128 {
		controlSessions.Unlock()
		apiError(w, 409, "control session unavailable")
		return
	}

	controlSessions.nodes[id] = true
	controlSessions.Unlock()

	defer func() {
		controlSessions.Lock()
		delete(controlSessions.nodes, id)
		controlSessions.Unlock()
	}()

	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}

	defer conn.CloseNow()

	registerMasterControl(id, conn)
	defer unregisterMasterControl(id, conn)
	conn.SetReadLimit(protocol.MaxInferenceStreamFrameBytes)

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	go func() {
		defer cancel()

		for ctx.Err() == nil {
			var event protocol.ControlEvent

			if err := wsjson.Read(
				ctx, conn, &event,
			); err != nil {
				return
			}

			if !controlAuthorized(ctx, id, credential) {
				return
			}

			if err := handleWorkerControlEvent(
				ctx, id, conn, event,
			); err != nil {
				return
			}
		}
	}()

	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()

	ping := time.NewTicker(15 * time.Second)
	defer ping.Stop()

	cancellationTicker := time.NewTicker(time.Second)
	defer cancellationTicker.Stop()

	var sent uint64

	log.Printf("Control connected: node=%s", id)
	defer log.Printf("Control disconnected: node=%s", id)

	for {
		event := controlLatest.Load()

		if event != nil && event.Sequence > sent {
			if !controlAuthorized(ctx, id, credential) {
				return
			}

			writeCtx, cancel := context.WithTimeout(
				ctx, 5*time.Second,
			)

			err := wsjson.Write(writeCtx, conn, event)
			cancel()

			if err != nil {
				return
			}

			sent = event.Sequence
		}

		select {
		case <-ctx.Done():
			return

		case <-ticker.C:

		case <-cancellationTicker.C:

			if err := deliverPendingInferenceCancellations(
				ctx, id, conn,
			); err != nil {
				return
			}

		case <-ping.C:
			pingCtx, cancel := context.WithTimeout(
				ctx, 5*time.Second,
			)

			authorized := controlAuthorized(
				pingCtx, id, credential,
			)

			if authorized {
				err = conn.Ping(pingCtx)
				if err == nil {
					err = wsjson.Write(
						pingCtx, conn,
						protocol.ControlEvent{Type: "keepalive"},
					)
				}

			}

			cancel()

			if !authorized || err != nil {
				return
			}
		}
	}
}
