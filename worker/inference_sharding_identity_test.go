package main

import (
	"ai-cluster/protocol"
	"testing"
)

func TestMaskedCUDAInventory(t *testing.T) {

	const gib uint64 = 1024 * 1024 * 1024

	devices := []protocol.InferenceShardDevice{
		{
			GPUUUID:    "GPU-11111111-1111-1111-1111-111111111111",
			ResourceID: "pci/0000:01:00.0",
			TotalBytes: 8 * gib,
			FreeBytes:  7 * gib,
		},
		{
			GPUUUID:    "GPU-22222222-2222-2222-2222-222222222222",
			ResourceID: "pci/0000:02:00.0",
			TotalBytes: 12 * gib,
			FreeBytes:  11 * gib,
		},
	}

	plan, err := protocol.PlanInferenceLayerSharding(
		12*gib,
		1024,
		devices,
	)

	if err != nil {
		t.Fatal(err)
	}

	inventory := func() *protocol.ComputeTelemetry {

		return &protocol.ComputeTelemetry{
			CUDAInitialized: true,
			CUDADevices: []protocol.CUDADevice{
				{
					Index:       0,
					UUID:        devices[0].GPUUUID,
					PCIBusID:    "0000:01:00.0",
					MemoryBytes: 8 * gib,
				},
				{
					Index:       1,
					UUID:        devices[1].GPUUUID,
					PCIBusID:    "0000:02:00.0",
					MemoryBytes: 12 * gib,
				},
			},
		}
	}

	if err := verifyMaskedCUDAInventory(
		inventory(),
		plan,
	); err != nil {
		t.Fatal(err)
	}

	cases := map[string]func(*protocol.ComputeTelemetry){

		"unexpected device": func(c *protocol.ComputeTelemetry) {

			c.CUDADevices = append(
				c.CUDADevices,
				protocol.CUDADevice{
					Index:       2,
					MemoryBytes: 8 * gib,
				},
			)
		},

		"missing device": func(c *protocol.ComputeTelemetry) {

			c.CUDADevices = c.CUDADevices[:1]
		},

		"duplicate index": func(c *protocol.ComputeTelemetry) {

			c.CUDADevices[1].Index = 0
		},

		"incorrect device order": func(c *protocol.ComputeTelemetry) {

			c.CUDADevices[0].Index = 1
			c.CUDADevices[1].Index = 0
		},

		"incorrect UUID": func(c *protocol.ComputeTelemetry) {

			c.CUDADevices[0].UUID =
				devices[1].GPUUUID
		},

		"incorrect PCI": func(c *protocol.ComputeTelemetry) {

			c.CUDADevices[0].PCIBusID =
				"0000:03:00.0"
		},

		"insufficient memory": func(c *protocol.ComputeTelemetry) {

			c.CUDADevices[0].MemoryBytes = 1
		},

		"probe failure": func(c *protocol.ComputeTelemetry) {

			c.CUDAInitialized = false
		},
	}

	for name, mutate := range cases {

		t.Run(name, func(t *testing.T) {

			current := inventory()

			mutate(current)

			if err := verifyMaskedCUDAInventory(
				current, plan,
			); err == nil {

				t.Fatal("Invalid CUDA inventory accepted")
			}
		})
	}
}
