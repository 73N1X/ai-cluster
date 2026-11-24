package main

import (
	"io"
	"net"
	"testing"
	"time"
)

func TestBenchmarkUpload(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()

	client.SetDeadline(time.Now().Add(10 * time.Second))

	result := make(chan error, 1)

	go func() {
		result <- handleBenchmarkConnection(server)
	}()

	if _, err := client.Write([]byte("ACB1U")); err != nil {
		t.Fatal(err)
	}

	if err := sendBenchmarkData(client); err != nil {
		t.Fatal(err)
	}

	ack := make([]byte, 1)

	if _, err := io.ReadFull(client, ack); err != nil {
		t.Fatal(err)
	}

	if ack[0] != 'K' {
		t.Fatal("Invalid upload acknowledgement")
	}

	if err := <-result; err != nil {
		t.Fatal(err)
	}
}

func TestBenchmarkDownload(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()

	client.SetDeadline(time.Now().Add(10 * time.Second))

	result := make(chan error, 1)

	go func() {
		result <- handleBenchmarkConnection(server)
	}()

	if _, err := client.Write([]byte("ACB1D")); err != nil {
		t.Fatal(err)
	}

	if err := receiveBenchmarkData(client); err != nil {
		t.Fatal(err)
	}

	if err := <-result; err != nil {
		t.Fatal(err)
	}
}

func TestBenchmarkInvalidProtocol(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()

	client.SetDeadline(time.Now().Add(10 * time.Second))

	result := make(chan error, 1)

	go func() {
		result <- handleBenchmarkConnection(server)
	}()

	if _, err := client.Write([]byte("BAD1U")); err != nil {
		t.Fatal(err)
	}

	if err := <-result; err == nil {
		t.Fatal("Invalid protocol accepted")
	}
}
