package main

import (
	"ai-cluster/protocol"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"tailscale.com/tsnet"
)

type NetworkManager struct {
	server  *tsnet.Server
	Address string
}

func startNetwork(
	ctx context.Context,
	master string,
	token string,
	node protocol.Node,
	dir string,
) (*NetworkManager, error) {

	identity := sha256.Sum256([]byte(master + "\n" + node.ID))
	stateDir := filepath.Join(dir, "network", fmt.Sprintf("%x", identity))

	if err := os.MkdirAll(stateDir, 0700); err != nil {
		return nil, err
	}

	var authKey string

	_, err := os.Stat(filepath.Join(stateDir, "tailscaled.state"))

	if os.IsNotExist(err) {
		var reply struct {
			AuthKey  string `json:"auth_key"`
			Hostname string `json:"hostname"`
		}

		_, err := post(
			ctx,
			master,
			token,
			"/api/v1/nodes/network/provision",
			node,
			200,
			&reply,
		)

		if err != nil {
			return nil, err
		}

		if !strings.HasPrefix(reply.AuthKey, "tskey-auth-") {
			return nil, fmt.Errorf("invalid network credential")
		}

		authKey = reply.AuthKey

	} else if err != nil {
		return nil, err
	}

	server := &tsnet.Server{
		Hostname:  "cluster-" + node.ID,
		Dir:       stateDir,
		AuthKey:   authKey,
		Ephemeral: false,
		Logf:      func(string, ...any) {},
	}

	connectCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()

	status, err := server.Up(connectCtx)

	if err != nil {
		server.Close()
		return nil, fmt.Errorf("private network connection failed: %w", err)
	}

	var address string

	for _, ip := range status.TailscaleIPs {
		if ip.Is4() {
			address = ip.String()
			break
		}
	}

	if address == "" {
		server.Close()
		return nil, fmt.Errorf("private IPv4 address unavailable")
	}

	return &NetworkManager{
		server:  server,
		Address: address,
	}, nil
}

func (n *NetworkManager) Close() error {
	return n.server.Close()
}
