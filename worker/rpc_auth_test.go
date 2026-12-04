package main

import (
	"net"
	"strings"
	"testing"
)

func TestRPCSessionAuthentication(t *testing.T) {

	token, err := generateRPCSessionToken()

	if err != nil {
		t.Fatal(err)
	}

	if len(token) != 64 {
		t.Fatal("Invalid session token size")
	}

	server, client := net.Pipe()

	defer server.Close()
	defer client.Close()

	result := make(chan error, 1)

	go func() {
		result <- authenticateRPCServer(
			server, token,
		)
	}()

	if err := authenticateRPCClient(
		client, token,
	); err != nil {
		t.Fatal(err)
	}

	if err := <-result; err != nil {
		t.Fatal(err)
	}
}

func TestRPCSessionAuthenticationRejected(t *testing.T) {

	server, client := net.Pipe()

	defer server.Close()
	defer client.Close()

	result := make(chan error, 1)

	go func() {

		defer server.Close()

		result <- authenticateRPCServer(
			server, strings.Repeat("a", 64),
		)
	}()

	err := authenticateRPCClient(
		client, strings.Repeat("b", 64),
	)

	if err == nil {
		t.Fatal("Unauthorized RPC client accepted")
	}

	if err := <-result; err == nil {
		t.Fatal("Invalid session credential accepted")
	}
}

func TestRPCPrivateAddressValidation(t *testing.T) {

	cases := map[string]bool{
		"100.64.0.1":      true,
		"100.127.255.254": true,
		"100.128.0.1":     false,
		"127.0.0.1":       false,
		"192.168.1.100":   false,
		"8.8.8.8":         false,
		"::1":             false,
		"example.com":     false,
		"":                false,
	}

	for address, expected := range cases {

		if validRPCPrivateAddress(address) != expected {

			t.Fatalf(
				"Unexpected RPC address validation: %s",
				address,
			)
		}
	}
}
