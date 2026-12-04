package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
)

func TestInferenceSlotIsolation(t *testing.T) {
	apiKey := strings.Repeat("a", 64)

	cases := []struct {
		name     string
		first    string
		second   string
		status   int
		expected bool
	}{
		{
			"Successful erase",
			`{"id_slot":0,"n_erased":128}`,
			`{"id_slot":0,"n_erased":0}`,
			200, true,
		},
		{
			"Already empty",
			`{"id_slot":0,"n_erased":0}`,
			`{"id_slot":0,"n_erased":0}`,
			200, true,
		},
		{
			"Wrong slot",
			`{"id_slot":1,"n_erased":128}`,
			"",
			200, false,
		},
		{
			"Missing slot identity",
			`{"n_erased":128}`,
			"",
			200, false,
		},
		{
			"Missing erased count",
			`{"id_slot":0}`,
			"",
			200, false,
		},
		{
			"Negative erased count",
			`{"id_slot":0,"n_erased":-1}`,
			"",
			200, false,
		},
		{
			"Remaining cached tokens",
			`{"id_slot":0,"n_erased":128}`,
			`{"id_slot":0,"n_erased":32}`,
			200, false,
		},
		{
			"Authentication rejected",
			"",
			"",
			401, false,
		},
		{
			"Server failure",
			"",
			"",
			500, false,
		},
		{
			"Malformed response",
			`invalid json`,
			"",
			200, false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32

			server := httptest.NewServer(
				http.HandlerFunc(
					func(w http.ResponseWriter, r *http.Request) {

						if r.Method != http.MethodPost ||
							r.URL.Path != "/slots/0" ||
							r.URL.Query().Get("action") != "erase" {

							w.WriteHeader(400)
							return
						}

						if r.Header.Get("Authorization") !=
							"Bearer "+apiKey {

							w.WriteHeader(401)
							return
						}

						call := calls.Add(1)

						w.WriteHeader(tc.status)

						if call == 1 {
							fmt.Fprint(w, tc.first)
						} else {
							fmt.Fprint(w, tc.second)
						}
					},
				),
			)

			defer server.Close()

			address, err := url.Parse(server.URL)

			if err != nil {
				t.Fatal(err)
			}

			port, err := strconv.Atoi(address.Port())

			if err != nil {
				t.Fatal(err)
			}

			client, err := newInferenceClient(port, apiKey)

			if err != nil {
				t.Fatal(err)
			}

			err = client.clearRequestState(
				context.Background(),
			)

			if (err == nil) != tc.expected {
				t.Fatal("Unexpected isolation result", err)
			}

			if tc.expected && calls.Load() != 2 {
				t.Fatal("Slot cleanup was not verified twice")
			}
		})
	}
}
