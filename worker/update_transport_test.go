package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestUpdateTransportHTTP11(t *testing.T) {
	server := httptest.NewUnstartedServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte(r.Proto))
		}),
	)

	server.EnableHTTP2 = true
	server.StartTLS()
	defer server.Close()

	transport := newUpdateTransport()
	defer transport.CloseIdleConnections()

	transport.TLSClientConfig.RootCAs =
		server.Client().Transport.(*http.Transport).
			TLSClientConfig.RootCAs

	client := &http.Client{
		Transport: transport,
		Timeout:   10 * time.Second,
	}

	response, err := client.Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()

	if response.Proto != "HTTP/1.1" {
		t.Fatalf("Unexpected protocol: %s", response.Proto)
	}

	if response.TLS.NegotiatedProtocol != "" &&
		response.TLS.NegotiatedProtocol != "http/1.1" {
		t.Fatalf("Unexpected ALPN: %s",
			response.TLS.NegotiatedProtocol)
	}

	t.Logf("Protocol: %s | ALPN: %q", response.Proto, response.TLS.NegotiatedProtocol)
}
