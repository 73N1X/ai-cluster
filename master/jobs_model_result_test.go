package main

import (
	"ai-cluster/protocol"
	"testing"
)

func TestModelJobResultValidation(t *testing.T) {
	setupModelTestCatalog(t)

	job := &protocol.Job{
		Type:            protocol.JobModelProvision,
		ModelID:         "qwen2.5-coder-7b-instruct-q4_k_m",
		CatalogSequence: 1,
	}

	model := protocol.ModelProvisionResult{
		ModelID:         job.ModelID,
		CatalogSequence: 1,
		Installed:       true,
		Verified:        true,
		FilesVerified:   1,
		TotalBytes:      4683073536,
		DurationMS:      300000,
	}

	valid := protocol.JobResult{
		Status: protocol.JobCompleted,
		Model:  &model,
	}

	if err := validateModelJobResult(
		job, &valid,
	); err != nil {
		t.Fatal(err)
	}

	cases := map[string]func(*protocol.ModelProvisionResult){

		"wrong model": func(m *protocol.ModelProvisionResult) {
			m.ModelID = "unknown"
		},

		"wrong sequence": func(m *protocol.ModelProvisionResult) {
			m.CatalogSequence = 2
		},

		"not installed": func(m *protocol.ModelProvisionResult) {
			m.Installed = false
		},

		"not verified": func(m *protocol.ModelProvisionResult) {
			m.Verified = false
		},

		"missing files": func(m *protocol.ModelProvisionResult) {
			m.FilesVerified = 0
		},

		"missing bytes": func(m *protocol.ModelProvisionResult) {
			m.TotalBytes = 0
		},

		"incorrect total size": func(m *protocol.ModelProvisionResult) {
			m.TotalBytes++
		},

		"incorrect file inventory": func(m *protocol.ModelProvisionResult) {
			m.FilesVerified++
		},

		"invalid duration": func(m *protocol.ModelProvisionResult) {
			m.DurationMS = -1
		},
	}

	for name, modify := range cases {
		t.Run(name, func(t *testing.T) {
			copyModel := model

			modify(&copyModel)

			result := protocol.JobResult{
				Status: protocol.JobCompleted,
				Model:  &copyModel,
			}

			if err := validateModelJobResult(
				job, &result,
			); err == nil {
				t.Fatal("Invalid model result accepted")
			}
		})
	}

	t.Log("Model result validation completed")
}
