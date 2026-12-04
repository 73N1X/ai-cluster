package protocol

import "testing"

func TestVulkanExecutionIdentity(t *testing.T) {

	cases := []struct {
		name     string
		identity PhysicalGPUIdentity
		expected string
		valid    bool
	}{
		{
			"PCI preferred",
			PhysicalGPUIdentity{
				PCIBusID:  "0000:03:00.0",
				LUID:      "5408010000000000",
				LUIDValid: true,
				NodeMask:  1,
			},
			"0000:03:00.0", true,
		},
		{
			"AMD LUID fallback",
			PhysicalGPUIdentity{
				LUID:      "5408010000000000",
				LUIDValid: true,
				NodeMask:  1,
			},
			"luid/5408010000000000/1", true,
		},
		{
			"Missing identity",
			PhysicalGPUIdentity{},
			"", false,
		},
		{
			"Zero LUID",
			PhysicalGPUIdentity{
				LUID:      "0000000000000000",
				LUIDValid: true,
				NodeMask:  1,
			},
			"", false,
		},
		{
			"Zero mask",
			PhysicalGPUIdentity{
				LUID:      "5408010000000000",
				LUIDValid: true,
			},
			"", false,
		},
		{
			"Invalid PCI cannot bypass validation",
			PhysicalGPUIdentity{
				PCIBusID:  "invalid",
				LUID:      "5408010000000000",
				LUIDValid: true,
				NodeMask:  1,
			},
			"", false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {

			actual, valid :=
				VulkanExecutionIdentity(tc.identity)

			if actual != tc.expected ||
				valid != tc.valid {

				t.Fatalf(
					"identity=%q valid=%t",
					actual, valid,
				)
			}

			if valid && !ValidVulkanExecutionIdentity(actual) {
				t.Fatal("Generated invalid identity")
			}
		})
	}
}

func TestVulkanExecutionIdentityUniqueness(t *testing.T) {

	device := VulkanDevice{
		Index:     0,
		UUID:      "GPU-00000000-0300-0000-0000-000000000000",
		LUID:      "5408010000000000",
		LUIDValid: true,
		NodeMask:  1,
	}

	if !UniqueVulkanExecutionIdentity(
		device, []VulkanDevice{device},
	) {
		t.Fatal("Valid LUID rejected")
	}

	duplicate := device
	duplicate.Index = 1

	if UniqueVulkanExecutionIdentity(
		device, []VulkanDevice{device, duplicate},
	) {
		t.Fatal("Duplicate UUID accepted")
	}

	duplicate.UUID =
		"GPU-aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"

	if UniqueVulkanExecutionIdentity(
		device, []VulkanDevice{device, duplicate},
	) {
		t.Fatal("Duplicate physical LUID accepted")
	}
}

func TestInvalidVulkanExecutionIdentityStrings(t *testing.T) {

	for _, value := range []string{
		"",
		"unknown id",
		"luid/0000000000000000/1",
		"luid/5408010000000000/0",
		"luid/5408010000000000/4294967296",
		"luid/5408010000000000/-1",
		"luid/5408010000000000/01",
	} {
		if ValidVulkanExecutionIdentity(value) {
			t.Fatalf("Accepted invalid identity: %q", value)
		}
	}
}
