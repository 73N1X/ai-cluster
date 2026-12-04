package main

import (
	"net/http"
	"net/url"
	"testing"
)

func TestModelDownloadAllowedURLs(t *testing.T) {
	cases := map[string]bool{
		"https://huggingface.co/Qwen/model":     true,
		"https://us.aws.cdn.hf.co/model":        true,
		"https://cas-bridge.xethub.hf.co/model": true,

		"http://huggingface.co/model":           false,
		"https://huggingface.co.evil.com/model": false,
		"https://evil.com/model":                false,
		"https://127.0.0.1/model":               false,
		"https://169.254.169.254/model":         false,
		"https://huggingface.co:8080/model":     false,
		"https://user@huggingface.co/model":     false,
		"https://huggingface.co/model#fragment": false,
	}

	for raw, expected := range cases {
		t.Run(raw, func(t *testing.T) {
			parsed, err := url.Parse(raw)

			if err != nil {
				t.Fatal(err)
			}

			if allowedModelDownloadURL(parsed) != expected {
				t.Fatal("Unexpected URL authorization")
			}
		})
	}
}

func TestModelDownloadRedirectPolicy(t *testing.T) {
	original, err := http.NewRequest(
		"GET",
		"https://huggingface.co/Qwen/model",
		nil,
	)

	if err != nil {
		t.Fatal(err)
	}

	original.Header.Set("Range", "bytes=65536-")

	redirected, err := http.NewRequest(
		"GET",
		"https://us.aws.cdn.hf.co/model",
		nil,
	)

	if err != nil {
		t.Fatal(err)
	}

	redirected.Header.Set("Authorization", "secret")
	redirected.Header.Set("Cookie", "session=secret")
	redirected.Header.Set("Referer", "https://example.com")
	redirected.Header.Set("Proxy-Authorization", "secret")

	if err := modelRedirectPolicy(
		redirected,
		[]*http.Request{original},
	); err != nil {
		t.Fatal(err)
	}

	for _, header := range []string{
		"Authorization",
		"Cookie",
		"Referer",
		"Proxy-Authorization",
	} {
		if redirected.Header.Get(header) != "" {
			t.Fatal("Sensitive header forwarded:", header)
		}
	}

	if redirected.Header.Get("Range") != "bytes=65536-" {
		t.Fatal("Resume range not preserved")
	}

	if redirected.Header.Get("Accept-Encoding") != "identity" {
		t.Fatal("Unexpected content encoding")
	}

	t.Log("Authorized CDN redirect accepted")
	t.Log("HTTP resume range preserved")
	t.Log("Sensitive headers removed")
}

func TestModelArtifactURLAuthorization(t *testing.T) {
	model := validTestModel()

	artifact := model.Files[0]

	address, err := modelArtifactURL(model, artifact)

	if err != nil || address == "" {
		t.Fatal("Authorized model URL rejected")
	}

	artifact.Filename = "unauthorized.gguf"

	if _, err := modelArtifactURL(
		model, artifact,
	); err == nil {
		t.Fatal("Unauthorized artifact accepted")
	}
}
