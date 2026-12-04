package protocol

import "testing"

func TestPhysicalGPUIdentity(t *testing.T) {

	base := PhysicalGPUIdentity{
		UUID:      "GPU-11111111-2222-3333-4444-555555555555",
		LUID:      "1234567890abcdef",
		LUIDValid: true,
		NodeMask:  1,
		PCIBusID:  "0000:01:00.0",
	}

	cases := []struct {
		name     string
		modify   func(*PhysicalGPUIdentity)
		expected GPUIdentityMatch
	}{
		{
			"Same physical GPU",
			func(d *PhysicalGPUIdentity) {},
			GPUIdentitySame,
		},
		{
			"Different backend UUID",
			func(d *PhysicalGPUIdentity) {
				d.UUID = "GPU-aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
			},
			GPUIdentitySame,
		},
		{
			"PCI only",
			func(d *PhysicalGPUIdentity) {
				d.LUID = ""
				d.LUIDValid = false
				d.NodeMask = 0
			},
			GPUIdentitySame,
		},
		{
			"LUID only",
			func(d *PhysicalGPUIdentity) {
				d.PCIBusID = ""
			},
			GPUIdentitySame,
		},
		{
			"Different PCI and LUID",
			func(d *PhysicalGPUIdentity) {
				d.PCIBusID = "0000:02:00.0"
				d.LUID = "abcdef1234567890"
			},
			GPUIdentityDifferent,
		},
		{
			"Contradictory PCI",
			func(d *PhysicalGPUIdentity) {
				d.PCIBusID = "0000:02:00.0"
			},
			GPUIdentityConflict,
		},
		{
			"Contradictory node mask",
			func(d *PhysicalGPUIdentity) {
				d.NodeMask = 2
			},
			GPUIdentityConflict,
		},
		{
			"Invalid identity",
			func(d *PhysicalGPUIdentity) {
				d.LUID = "invalid"
				d.PCIBusID = "invalid"
			},
			GPUIdentityUnknown,
		},
		{
			"UUID only",
			func(d *PhysicalGPUIdentity) {
				d.LUID = ""
				d.LUIDValid = false
				d.NodeMask = 0
				d.PCIBusID = ""
			},
			GPUIdentityUnknown,
		},
	}

	for _, tc := range cases {

		t.Run(tc.name, func(t *testing.T) {

			candidate := base

			tc.modify(&candidate)

			actual := ComparePhysicalGPUIdentity(
				base,
				candidate,
			)

			if actual != tc.expected {
				t.Fatalf(
					"Identity result=%d expected=%d",
					actual,
					tc.expected,
				)
			}
		})
	}
}
