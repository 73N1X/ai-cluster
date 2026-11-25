package main

import "testing"

func TestAutomaticModelTargeting(t *testing.T) {
	t.Setenv("CLUSTER_TARGETED_MODEL", "qwen3")
	t.Setenv("CLUSTER_TARGETED_MODEL_WORKERS", "bourne2")

	if !automaticModelAllowed("bourne2", "qwen3") {
		t.Fatal("Target worker rejected")
	}

	if automaticModelAllowed("zenpc", "qwen3") {
		t.Fatal("Non-target worker accepted")
	}

	if !automaticModelAllowed("zenpc", "qwen2.5") {
		t.Fatal("Existing model blocked")
	}

	t.Setenv("CLUSTER_TARGETED_MODEL_WORKERS", "")

	if automaticModelAllowed("bourne2", "qwen3") {
		t.Fatal("Empty allowlist must deny targeted model")
	}

	t.Setenv("CLUSTER_TARGETED_MODEL", "")

	if !automaticModelAllowed("zenpc", "qwen3") {
		t.Fatal("Default provisioning changed")
	}
}
