package main

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"time"
)

func waitRPCProcessReady(
	ctx context.Context,
	process *supervisedInferenceProcess,
	port int,
) error {

	if process == nil ||
		port < 1024 ||
		port > 65535 {

		return fmt.Errorf(
			"invalid RPC process readiness",
		)
	}

	ctx, cancel := context.WithTimeout(
		ctx, 30*time.Second,
	)

	defer cancel()

	endpoint := net.JoinHostPort(
		"127.0.0.1",
		strconv.Itoa(port),
	)

	ticker := time.NewTicker(
		250 * time.Millisecond,
	)

	defer ticker.Stop()

	for {

		select {

		case <-process.Done():

			return fmt.Errorf(
				"RPC process exited during startup",
			)

		case <-ctx.Done():

			return ctx.Err()

		case <-ticker.C:

			dialer := net.Dialer{
				Timeout: 500 * time.Millisecond,
			}

			conn, err := dialer.DialContext(
				ctx, "tcp4", endpoint,
			)

			if err != nil {
				continue
			}

			conn.Close()

			select {

			case <-process.Done():

				return fmt.Errorf(
					"RPC process exited after startup",
				)

			default:

				return nil
			}
		}
	}
}
