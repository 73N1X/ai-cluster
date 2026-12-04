package protocol

import "testing"

func TestPhysicalGPUResourceCanonicalIdentity(t *testing.T) {

	first := PhysicalGPUIdentity{
		UUID:     "GPU-11111111-1111-1111-1111-111111111111",
		PCIBusID: "0000:0A:00.0",
	}

	second := PhysicalGPUIdentity{
		UUID:     "gpu-22222222-2222-2222-2222-222222222222",
		PCIBusID: "0000:0a:00.0",
	}

	a, validA := PhysicalGPUResourceID(first)
	b, validB := PhysicalGPUResourceID(second)

	if !validA || !validB ||
		a != b ||
		a != "pci/0000:0a:00.0" {

		t.Fatalf(
			"Canonical identity mismatch: %q %q",
			a, b,
		)
	}

	second.PCIBusID = "0000:0b:00.0"

	c, valid := PhysicalGPUResourceID(second)

	if !valid || c == a {
		t.Fatal("Independent physical GPUs collapsed")
	}
}

func TestPhysicalGPUResourceValidation(t *testing.T) {

	invalid := []string{
		"",
		"gpu-only",
		"0000:01:00.0",
		"pci/0000:01:00.8",
		"pci/0000:01:20.0",
		"pci/0000:0A:00.0",
		"pci/../../invalid",
	}

	for _, resource := range invalid {

		if ValidGPUResourceID(resource) {
			t.Fatalf(
				"Invalid resource accepted: %q",
				resource,
			)
		}
	}

	if !ValidGPUResourceID("pci/0000:01:00.0") {
		t.Fatal("Valid PCI resource rejected")
	}

	if _, valid := PhysicalGPUResourceID(
		PhysicalGPUIdentity{
			UUID: "gpu-without-pci",
		},
	); valid {

		t.Fatal("UUID-only identity accepted")
	}
}
