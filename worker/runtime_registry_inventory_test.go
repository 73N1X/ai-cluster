package main

import (
	"ai-cluster/protocol"
	"reflect"
	"testing"
)

func TestReconcileInstalledRuntimeIDs(t *testing.T) {

	catalog := &protocol.RuntimeCatalog{
		Runtimes: []protocol.RuntimeDistribution{
			{ID: "cuda12"},
			{ID: "cuda13"},
			{ID: "vulkan"},
		},
	}

	installed, err := reconcileInstalledRuntimeIDs(
		catalog,
		[]string{"cuda12"},
		"vulkan",
	)

	if err != nil {
		t.Fatal(err)
	}

	expected := []string{"cuda12", "vulkan"}

	if !reflect.DeepEqual(installed, expected) {
		t.Fatalf("Unexpected inventory: %v", installed)
	}
}

func TestReconcileInstalledRuntimeIDsRevoked(t *testing.T) {

	catalog := &protocol.RuntimeCatalog{
		Runtimes: []protocol.RuntimeDistribution{
			{ID: "vulkan"},
		},
	}

	installed, err := reconcileInstalledRuntimeIDs(
		catalog,
		[]string{"cuda12", "cuda13", "vulkan"},
		"vulkan",
	)

	if err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(installed, []string{"vulkan"}) {
		t.Fatalf("Unauthorized runtime retained: %v", installed)
	}
}

func TestReconcileInstalledRuntimeIDsUnauthorized(t *testing.T) {

	catalog := &protocol.RuntimeCatalog{
		Runtimes: []protocol.RuntimeDistribution{
			{ID: "cuda12"},
		},
	}

	_, err := reconcileInstalledRuntimeIDs(
		catalog,
		[]string{"cuda12"},
		"unauthorized",
	)

	if err == nil {
		t.Fatal("Unauthorized installation accepted")
	}
}

func TestReconcileInstalledRuntimeIDsDeduplicated(t *testing.T) {

	catalog := &protocol.RuntimeCatalog{
		Runtimes: []protocol.RuntimeDistribution{
			{ID: "cuda12"},
			{ID: "vulkan"},
		},
	}

	installed, err := reconcileInstalledRuntimeIDs(
		catalog,
		[]string{"cuda12", "cuda12", "vulkan"},
		"vulkan",
	)

	if err != nil {
		t.Fatal(err)
	}

	expected := []string{"cuda12", "vulkan"}

	if !reflect.DeepEqual(installed, expected) {
		t.Fatalf("Duplicate installation retained: %v", installed)
	}
}
