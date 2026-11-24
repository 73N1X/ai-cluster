package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

var tailscaleClient = &http.Client{
	Timeout: 15 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

func tailscaleAccessToken(ctx context.Context) (string, error) {
	id := os.Getenv("TS_CLIENT_ID")
	secret := os.Getenv("TS_CLIENT_SECRET")

	if id == "" || secret == "" {
		return "", fmt.Errorf("Tailscale OAuth is not configured")
	}

	form := url.Values{
		"grant_type":    {"client_credentials"},
		"client_id":     {id},
		"client_secret": {secret},
	}

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		"https://api.tailscale.com/api/v2/oauth/token",
		strings.NewReader(form.Encode()),
	)
	if err != nil {
		return "", err
	}

	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := tailscaleClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Tailscale OAuth HTTP %d", resp.StatusCode)
	}

	var result struct {
		AccessToken string `json:"access_token"`
	}

	err = json.NewDecoder(io.LimitReader(resp.Body, 65536)).Decode(&result)
	if err != nil {
		return "", err
	}

	if result.AccessToken == "" {
		return "", fmt.Errorf("empty OAuth access token")
	}

	return result.AccessToken, nil
}

func createNetworkAuthKey(ctx context.Context) (string, error) {
	accessToken, err := tailscaleAccessToken(ctx)
	if err != nil {
		return "", err
	}

	tailnet := os.Getenv("TS_TAILNET")
	if tailnet == "" {
		tailnet = "-"
	}

	tag := os.Getenv("TS_WORKER_TAG")
	if tag != "tag:leonidas-worker" {
		return "", fmt.Errorf("invalid worker tag")
	}

	payload := map[string]any{
		"capabilities": map[string]any{
			"devices": map[string]any{
				"create": map[string]any{
					"reusable":      false,
					"ephemeral":     false,
					"preauthorized": true,
					"tags":          []string{tag},
				},
			},
		},
		"expirySeconds": 600,
		"description":   "AI Cluster Worker",
	}

	data, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}

	endpoint := "https://api.tailscale.com/api/v2/tailnet/" +
		url.PathEscape(tailnet) + "/keys"

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		endpoint,
		bytes.NewReader(data),
	)
	if err != nil {
		return "", err
	}

	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Content-Type", "application/json")

	resp, err := tailscaleClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 && resp.StatusCode != 201 {
		return "", fmt.Errorf("Tailscale key creation HTTP %d", resp.StatusCode)
	}

	var result struct {
		Key string `json:"key"`
	}

	err = json.NewDecoder(io.LimitReader(resp.Body, 65536)).Decode(&result)
	if err != nil {
		return "", err
	}

	if !strings.HasPrefix(result.Key, "tskey-auth-") {
		return "", fmt.Errorf("invalid network auth key")
	}

	return result.Key, nil
}
