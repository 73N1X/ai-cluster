package main

import (
	"ai-cluster/protocol"
	"math"
	"testing"
)

func TestTransferValidation(t *testing.T) {
	cases := []struct {
		name   string
		result protocol.TransferMeasurement
		valid  bool
	}{
		{
			name: "Completed",
			result: protocol.TransferMeasurement{
				Bytes:      8 * 1024 * 1024,
				DurationMS: 8000,
				Mbps:       8.388608,
				Completed:  true,
			},
			valid: true,
		},
		{
			name: "Partial",
			result: protocol.TransferMeasurement{
				Bytes:      3 * 1024 * 1024,
				DurationMS: 60000,
				Mbps:       0.41943,
				Error:      "i/o timeout",
			},
			valid: true,
		},
		{
			name: "NegativeBytes",
			result: protocol.TransferMeasurement{
				Bytes: -1,
			},
		},
		{
			name: "OversizedTransfer",
			result: protocol.TransferMeasurement{
				Bytes: 9 * 1024 * 1024,
			},
		},
		{
			name: "InvalidCompletion",
			result: protocol.TransferMeasurement{
				Bytes:     1024,
				Completed: true,
			},
		},
		{
			name: "InfiniteSpeed",
			result: protocol.TransferMeasurement{
				Mbps: math.Inf(1),
			},
		},
		{
			name: "NaNSpeed",
			result: protocol.TransferMeasurement{
				Mbps: math.NaN(),
			},
		},
		{
			name: "NegativeDuration",
			result: protocol.TransferMeasurement{
				DurationMS: -1,
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateTransfer(tc.result)

			if (err == nil) != tc.valid {
				t.Fatalf("Unexpected validation: %v", err)
			}
		})
	}
}
