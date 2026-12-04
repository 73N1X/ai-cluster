package main

import (
	"ai-cluster/protocol"
	"context"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func controlEndpoint(master string) (string, error) {
	endpoint, err := url.Parse(master)
	if err != nil {
		return "", err
	}

	if endpoint.Scheme == "https" {
		endpoint.Scheme = "wss"
	} else {
		endpoint.Scheme = "ws"
	}

	endpoint.Path += "/api/v1/nodes/control"

	return endpoint.String(), nil
}

func runWorkerControl(
	ctx context.Context,
	master, credential, nodeID string,
	wake chan<- struct{},
) {
	if updateChannel != "dev" && updateChannel != "stable" {
		return
	}

	endpoint, err := controlEndpoint(master)
	if err != nil {
		return
	}

	current, err := strconv.ParseUint(
		releaseSequence, 10, 64,
	)
	if err != nil {
		return
	}

	headers := http.Header{}
	headers.Set("Authorization", "Bearer "+credential)
	headers.Set("X-Cluster-Node-ID", nodeID)

	transport := newUpdateTransport()
	defer transport.CloseIdleConnections()

	httpClient := &http.Client{
		Transport: transport,
		CheckRedirect: func(
			*http.Request, []*http.Request,
		) error {
			return http.ErrUseLastResponse
		},
	}

	backoff := 2 * time.Second
	lastNotified := current

	for ctx.Err() == nil {
		dialCtx, cancel := context.WithTimeout(
			ctx, 15*time.Second,
		)

		conn, _, err := websocket.Dial(
			dialCtx,
			endpoint,
			&websocket.DialOptions{
				HTTPClient: httpClient,
				HTTPHeader: headers,
			},
		)

		cancel()

		if err == nil {
			started := time.Now()

			log.Print("Real-time control channel connected")

			conn.SetReadLimit(protocol.MaxInferenceStreamFrameBytes)

			registerWorkerControl(conn)

			for ctx.Err() == nil {
				var event protocol.ControlEvent

				readCtx, stopRead := context.WithTimeout(
					ctx, 45*time.Second,
				)

				err = wsjson.Read(readCtx, conn, &event)
				stopRead()

				if err != nil {
					break
				}

				if handleInferenceControlEvent(conn, event) {
					continue
				}

				if event.Type != protocol.ControlUpdateAvailable ||
					event.Channel != updateChannel ||
					event.Sequence <= lastNotified {
					continue
				}

				lastNotified = event.Sequence

				log.Printf(
					"Real-time update notification: sequence=%d",
					event.Sequence,
				)

				select {
				case wake <- struct{}{}:
				default:
				}
			}

			unregisterWorkerControl(conn)
			cancelDisconnectedInferenceStreams(conn)
			conn.CloseNow()

			if time.Since(started) >= 30*time.Second {
				backoff = 2 * time.Second
			}
		}

		if ctx.Err() != nil {
			return
		}

		timer := time.NewTimer(backoff)

		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}

		if backoff < 30*time.Second {
			backoff *= 2
			if backoff > 30*time.Second {
				backoff = 30 * time.Second
			}
		}
	}
}
