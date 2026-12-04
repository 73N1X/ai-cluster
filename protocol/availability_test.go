package protocol

import (
	"encoding/json"
	"testing"
	"time"
)

func TestWorkerPresentationStatuses(t *testing.T) {

	now := time.Now().UTC()

	cases := []struct {
		name      string
		available bool
		report    *WorkerAvailabilityReport
		expected  string
	}{
		{
			"legacy-online",
			true,
			nil,
			"Online",
		},
		{
			"legacy-unavailable",
			false,
			nil,
			"Unavailable",
		},
		{
			"computing",
			true,
			&WorkerAvailabilityReport{
				Accepting: true,
				Active:    1,
				State:     "computing",
			},
			"Computing",
		},
		{
			"gaming",
			false,
			&WorkerAvailabilityReport{
				State:   "protected",
				Reasons: []string{"gaming"},
			},
			"Gaming",
		},
		{
			"manual-pause",
			false,
			&WorkerAvailabilityReport{
				State:   "paused",
				Reasons: []string{"manual_pause"},
			},
			"Paused",
		},
		{
			"external-gpu",
			false,
			&WorkerAvailabilityReport{
				State:   "protected",
				Reasons: []string{"external_gpu"},
			},
			"Protected",
		},
		{
			"updating",
			false,
			&WorkerAvailabilityReport{
				State:    "maintenance",
				Reasons:  []string{"maintenance"},
				Updating: true,
			},
			"Updating",
		},
		{
			"thermal",
			false,
			&WorkerAvailabilityReport{
				State:   "protected",
				Reasons: []string{"thermal"},
			},
			"Thermal",
		},
		{
			"multiple-restrictions",
			false,
			&WorkerAvailabilityReport{
				State: "protected",
				Reasons: []string{
					"gaming",
					"external_gpu",
					"thermal",
				},
			},
			"Thermal",
		},
		{
			"maintenance-not-update",
			false,
			&WorkerAvailabilityReport{
				State:   "maintenance",
				Reasons: []string{"maintenance"},
			},
			"Maintenance",
		},
		{
			"invalid-report",
			false,
			&WorkerAvailabilityReport{
				State:   "protected",
				Reasons: []string{"unknown_reason"},
			},
			"Unavailable",
		},
	}

	for _, tc := range cases {

		t.Run(tc.name, func(t *testing.T) {

			node := Node{
				Available:    tc.available,
				Availability: tc.report,
				LastSeen:     now,
			}

			result := DescribeWorkerAvailability(
				node, now, 20*time.Second,
			)

			if result.Status != tc.expected {

				t.Fatalf(
					"want %s got %s",
					tc.expected,
					result.Status,
				)
			}

			if !result.Connected {

				t.Fatal("connected node marked offline")
			}

			offline := DescribeWorkerAvailability(
				node,
				now.Add(time.Minute),
				20*time.Second,
			)

			if offline.Status != "Offline" ||
				offline.Connected ||
				offline.Accepting {

				t.Fatal("stale heartbeat not excluded")
			}
		})
	}
}

func TestAvailabilityJSONCompatibility(t *testing.T) {

	var old Node

	err := json.Unmarshal(
		[]byte(`{"available":false,"hostname":"legacy"}`),
		&old,
	)

	if err != nil ||
		old.Availability != nil {

		t.Fatal("legacy Worker JSON incompatible")
	}

	original := Node{

		Available: false,

		Availability: &WorkerAvailabilityReport{

			State: "protected",

			Reasons: []string{
				"gaming",
				"external_gpu",
			},
		},
	}

	raw, err := json.Marshal(original)

	if err != nil {
		t.Fatal(err)
	}

	var decoded Node

	if err := json.Unmarshal(
		raw, &decoded,
	); err != nil {

		t.Fatal(err)
	}

	if decoded.Availability == nil ||
		len(decoded.Availability.Reasons) != 2 {

		t.Fatal("availability reasons lost")
	}
}
