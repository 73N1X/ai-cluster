package main

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestNetworkProvisioner(t *testing.T) {
	if os.Getenv("CLUSTER_TEST_TAILSCALE") != "1" {
		t.Skip("External API test disabled")
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		40*time.Second,
	)
	defer cancel()

	key, err := createNetworkAuthKey(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if len(key) == 0 {
		t.Fatal("Empty authentication key")
	}

	t.Log("OAuth authentication: OK")
	t.Log("Network auth key creation: OK")
	t.Log("Authentication key not displayed")
}
