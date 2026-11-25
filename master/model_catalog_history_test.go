package main

import (
	"ai-cluster/protocol"
	"testing"
)

func TestCompatibleModelDistribution(t *testing.T) {
	setupModelTestCatalog(t)

	previous := *masterModelCatalog
	current := previous
	current.Sequence = previous.Sequence + 1

	modelID := previous.Models[0].ID

	t.Run("unchanged distribution", func(t *testing.T) {
		_, err := compatibleModelDistribution(
			&previous, &current, modelID,
		)
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("changed revision", func(t *testing.T) {
		changed := current

		changed.Models = append(
			[]protocol.ModelDistribution(nil),
			current.Models...,
		)

		changed.Models[0].Revision = "different"

		if _, err := compatibleModelDistribution(
			&previous, &changed, modelID,
		); err == nil {
			t.Fatal("Changed revision accepted")
		}
	})

	t.Run("changed artifact hash", func(t *testing.T) {
		changed := current

		changed.Models = append(
			[]protocol.ModelDistribution(nil),
			current.Models...,
		)

		changed.Models[0].Files = append(
			[]protocol.ModelArtifact(nil),
			current.Models[0].Files...,
		)

		changed.Models[0].Files[0].SHA256 = "different"

		if _, err := compatibleModelDistribution(
			&previous, &changed, modelID,
		); err == nil {
			t.Fatal("Changed artifact accepted")
		}
	})

	t.Run("removed model", func(t *testing.T) {
		changed := current
		changed.Models = nil

		if _, err := compatibleModelDistribution(
			&previous, &changed, modelID,
		); err == nil {
			t.Fatal("Removed model accepted")
		}
	})

	t.Run("future sequence", func(t *testing.T) {
		if _, err := compatibleModelDistribution(
			&current, &previous, modelID,
		); err == nil {
			t.Fatal("Future sequence accepted")
		}
	})

	t.Run("different channel", func(t *testing.T) {
		changed := current
		changed.Channel = "other"

		if _, err := compatibleModelDistribution(
			&previous, &changed, modelID,
		); err == nil {
			t.Fatal("Different channel accepted")
		}
	})
}
