package main

import (
	"ai-cluster/protocol"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestInferenceHTTPClient(t *testing.T) {
	apiKey := strings.Repeat("a", 64)

	const modelID = "test-coder"

	var ready atomic.Bool
	var invalidResponse atomic.Bool

	mux := http.NewServeMux()

	mux.HandleFunc(
		"/health",
		func(w http.ResponseWriter, r *http.Request) {

			if !ready.Load() {
				w.WriteHeader(503)
				return
			}

			fmt.Fprint(w, `{"status":"ok"}`)
		},
	)

	mux.HandleFunc(
		"/v1/models",
		func(w http.ResponseWriter, r *http.Request) {

			if r.Header.Get("Authorization") !=
				"Bearer "+apiKey {
				w.WriteHeader(401)
				return
			}

			fmt.Fprint(
				w,
				`{"data":[{"id":"test-coder"}]}`,
			)
		},
	)

	mux.HandleFunc(
		"/v1/chat/completions",
		func(w http.ResponseWriter, r *http.Request) {

			if r.Header.Get("Authorization") !=
				"Bearer "+apiKey {
				w.WriteHeader(401)
				return
			}

			var request inferenceChatRequest

			if err := json.NewDecoder(
				r.Body,
			).Decode(&request); err != nil {
				w.WriteHeader(400)
				return
			}

			if request.Model != modelID ||
				request.Stream ||
				request.MaxTokens != 128 ||
				len(request.Messages) != 1 ||
				request.Messages[0].Role != "user" ||
				request.Messages[0].Content !=
					"Write a Go function." {
				w.WriteHeader(400)
				return
			}

			if invalidResponse.Load() {
				fmt.Fprint(w, `{"choices":[]}`)
				return
			}

			fmt.Fprint(w, `{
                "choices":[{
                    "message":{
                        "role":"assistant",
                        "content":"func Add(a, b int) int { return a + b }"
                    },
                    "finish_reason":"stop"
                }],
                "usage":{
                    "prompt_tokens":20,
                    "completion_tokens":16,
                    "total_tokens":36
                },
                "timings":{
                    "prompt_ms":10,
                    "predicted_ms":200,
                    "prompt_per_second":2000,
                    "predicted_per_second":80
                }
            }`)
		},
	)

	server := httptest.NewServer(mux)

	defer server.Close()

	address, err := url.Parse(server.URL)

	if err != nil {
		t.Fatal(err)
	}

	port, err := strconv.Atoi(
		address.Port(),
	)

	if err != nil {
		t.Fatal(err)
	}

	client, err := newInferenceClient(
		port, apiKey,
	)

	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		10*time.Second,
	)

	defer cancel()

	healthy, err := client.health(ctx)

	if err != nil || healthy {
		t.Fatal("Loading model reported ready", err)
	}

	ready.Store(true)

	healthy, err = client.health(ctx)

	if err != nil || !healthy {
		t.Fatal("Ready model not recognized", err)
	}

	t.Log("Health transitions verified")

	if err := client.verifyModel(
		ctx, modelID,
	); err != nil {
		t.Fatal(err)
	}

	if err := client.verifyModel(
		ctx, "wrong-model",
	); err == nil {
		t.Fatal("Incorrect model identity accepted")
	}

	t.Log("Model identity and authentication verified")

	request := &protocol.InferenceRequest{
		Prompt:        "Write a Go function.",
		ContextTokens: 2048,
		MaxTokens:     128,
		Temperature:   0.2,
	}

	result, err := client.complete(
		ctx,
		modelID,
		"test-runtime",
		request,
	)

	if err != nil {
		t.Fatal(err)
	}

	if result.GeneratedTokens != 16 ||
		result.PromptTokens != 20 ||
		result.TokensPerSecond != 80 ||
		result.GenerationMS != 200 ||
		result.Text == "" {
		t.Fatal("Incorrect inference result")
	}

	t.Log("Generated text:", result.Text)
	t.Log("Generated tokens:", result.GeneratedTokens)
	t.Log("Tokens per second:", result.TokensPerSecond)

	invalidResponse.Store(true)

	if _, err := client.complete(
		ctx,
		modelID,
		"test-runtime",
		request,
	); err == nil {
		t.Fatal("Malformed inference response accepted")
	}

	t.Log("Malformed response correctly rejected")

	cancelled, stop := context.WithCancel(ctx)

	stop()

	if _, err := client.complete(
		cancelled,
		modelID,
		"test-runtime",
		request,
	); err == nil {
		t.Fatal("Cancelled request accepted")
	}

	t.Log("Inference cancellation verified")
}

func TestInferenceHTTPRestrictions(t *testing.T) {
	apiKey := strings.Repeat("b", 64)

	var redirected atomic.Bool

	mux := http.NewServeMux()

	mux.HandleFunc(
		"/health",
		func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(
				w, r, "/redirected", 302,
			)
		},
	)

	mux.HandleFunc(
		"/redirected",
		func(w http.ResponseWriter, r *http.Request) {
			redirected.Store(true)

			fmt.Fprint(w, `{"status":"ok"}`)
		},
	)

	mux.HandleFunc(
		"/v1/models",
		func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(
				w,
				strings.Repeat(
					"a",
					inferenceHTTPResponseLimit+1,
				),
			)
		},
	)

	server := httptest.NewServer(mux)

	defer server.Close()

	address, err := url.Parse(server.URL)

	if err != nil {
		t.Fatal(err)
	}

	port, err := strconv.Atoi(address.Port())

	if err != nil {
		t.Fatal(err)
	}

	client, err := newInferenceClient(
		port, apiKey,
	)

	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		10*time.Second,
	)

	defer cancel()

	if _, err := client.health(ctx); err == nil {
		t.Fatal("HTTP redirect accepted")
	}

	if redirected.Load() {
		t.Fatal("HTTP redirect followed")
	}

	t.Log("HTTP redirects blocked")

	if err := client.verifyModel(
		ctx, "test-coder",
	); err == nil {
		t.Fatal("Oversized response accepted")
	}

	t.Log("HTTP response size limit enforced")

	if client.baseURL != fmt.Sprintf(
		"http://127.0.0.1:%d", port,
	) {
		t.Fatal("Non-loopback endpoint accepted")
	}

	t.Log("Loopback-only endpoint verified")
}
