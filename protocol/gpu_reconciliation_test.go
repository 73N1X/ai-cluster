package protocol

import "testing"

func TestReconcileVulkanCUDADevices(t *testing.T) {

	cuda := []CUDADevice{
		{
			UUID:      "GPU-11111111-2222-3333-4444-555555555555",
			PCIBusID:  "0000:01:00.0",
			LUID:      "1234567890abcdef",
			LUIDValid: true,
			NodeMask:  1,
		},
	}

	vulkan := []VulkanDevice{
		{
			Index:     0,
			UUID:      "GPU-aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee",
			PCIBusID:  "0000:01:00.0",
			LUID:      "1234567890abcdef",
			LUIDValid: true,
			NodeMask:  1,
		},
		{
			Index:    1,
			UUID:     "GPU-bbbbbbbb-cccc-dddd-eeee-ffffffffffff",
			PCIBusID: "0000:02:00.0",
		},
		{
			Index: 2,
			UUID:  "GPU-cccccccc-dddd-eeee-ffff-aaaaaaaaaaaa",
		},
		{
			Index:     3,
			PCIBusID:  "0000:03:00.0",
			LUID:      "1234567890abcdef",
			LUIDValid: true,
			NodeMask:  1,
		},
	}

	matches := ReconcileVulkanCUDADevices(
		cuda,
		vulkan,
	)

	if len(matches) != 4 {
		t.Fatal("Incorrect reconciliation count")
	}

	expected := []string{
		"matched",
		"unmatched",
		"unknown",
		"conflict",
	}

	for i, match := range matches {

		if match.Status != expected[i] {

			t.Fatalf(
				"GPU %d: status=%s expected=%s",
				i,
				match.Status,
				expected[i],
			)
		}
	}

	if matches[0].CUDAUUID != cuda[0].UUID {
		t.Fatal("Incorrect physical CUDA association")
	}

	t.Log("Duplicate physical GPU correctly associated")
	t.Log("Separate physical GPU correctly identified")
	t.Log("Unknown identity preserved")
	t.Log("Conflicting identity rejected")
}
