package main

import (
	"ai-cluster/protocol"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func TestWorkerControlGateway(t *testing.T) {
	setupJobTest(t)
	t.Setenv("CLUSTER_CHANNEL", "dev")

	id := strings.Repeat("a", 32)
	credential := strings.Repeat("b", 64)

	insertJobTestNode(t, id, credential, "100.64.0.1")

	previous := controlLatest.Load()
	defer controlLatest.Store(previous)

	controlLatest.Store(&protocol.ControlEvent{
		Type:     protocol.ControlUpdateAvailable,
		Channel:  "dev",
		Sequence: 16,
		Version:  "0.5.4-dev",
	})

	server := httptest.NewServer(
		http.HandlerFunc(serveWorkerControl),
	)
	defer server.Close()

	endpoint := "ws" + strings.TrimPrefix(server.URL, "http")

	ctx, cancel := context.WithTimeout(
		context.Background(), 10*time.Second,
	)
	defer cancel()

	headers := http.Header{}
	headers.Set("X-Cluster-Node-ID", id)
	headers.Set("Authorization", "Bearer "+strings.Repeat("f", 64))

	rejected, response, err := websocket.Dial(
		ctx, endpoint,
		&websocket.DialOptions{
			HTTPHeader: headers,
		},
	)

	if rejected != nil {
		rejected.CloseNow()
	}

	if err == nil || response == nil ||
		response.StatusCode != 401 {
		t.Fatal("Unauthorized control connection accepted")
	}

	t.Log("Unauthorized connection rejected")

	headers.Set("Authorization", "Bearer "+credential)

	conn, _, err := websocket.Dial(
		ctx, endpoint,
		&websocket.DialOptions{
			HTTPHeader: headers,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()

	var event protocol.ControlEvent

	if err := wsjson.Read(ctx, conn, &event); err != nil {
		t.Fatal(err)
	}

	if event.Sequence != 16 ||
		event.Type != protocol.ControlUpdateAvailable {
		t.Fatal("Initial release notification invalid")
	}

	t.Log("Authenticated WebSocket established")
	t.Log("Initial release notification received")

	controlLatest.Store(&protocol.ControlEvent{
		Type:     protocol.ControlUpdateAvailable,
		Channel:  "dev",
		Sequence: 17,
		Version:  "0.5.5-dev",
	})

	started := time.Now()

	if err := wsjson.Read(ctx, conn, &event); err != nil {
		t.Fatal(err)
	}

	if event.Sequence != 17 {
		t.Fatal("Updated release notification missing")
	}

	elapsed := time.Since(started)

	if elapsed > 3*time.Second {
		t.Fatal("Release notification too slow", elapsed)
	}

	t.Log("Live update notification received in", elapsed)
}
