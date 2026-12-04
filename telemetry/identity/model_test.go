package identity

import "testing"

func TestLUIDValidation(t *testing.T) {

	valid := "9d3c010000000000"

	if CanonicalLUID(valid) != valid {
		t.Fatal("valid LUID rejected")
	}

	for _, value := range []string{
		"",
		"0000000000000000",
		"1234",
		"zzzzzzzzzzzzzzzz",
	} {

		if CanonicalLUID(value) != "" {
			t.Fatalf("invalid LUID accepted: %s", value)
		}
	}
}

func TestBDFValidation(t *testing.T) {

	value, err := FormatBDF(3, 0, 0)

	if err != nil || value != "03:00.0" {
		t.Fatalf("unexpected BDF: %s %v", value, err)
	}

	for _, value := range []string{
		"00:00.0",
		"03:20.0",
		"03:00.8",
		"0000:03:00.0",
		"invalid",
	} {

		if CanonicalBDF(value) != "" {
			t.Fatalf("invalid BDF accepted: %s", value)
		}
	}
}

func TestRX5700XTReconciliation(t *testing.T) {

	const luid = "9d3c010000000000"
	const uuid = "GPU-00000000-0300-0000-0000-000000000000"

	vulkan := []VulkanDevice{
		{
			UUID:      uuid,
			LUID:      luid,
			LUIDValid: true,
			NodeMask:  1,
			VendorID:  0x1002,
			DeviceID:  0x731f,
		},
	}

	adlx := []ADLXDevice{
		{
			AdapterLUID: luid,
			LUIDValid:   true,
		},
	}

	adl := []string{"03:00.0"}

	bridges := []Bridge{
		{
			LUID:          luid,
			BDF:           "03:00.0",
			PhysicalCount: 1,
			Source:        "D3DKMT",
		},
	}

	result, err := ReconcileAMD(
		vulkan, adlx, adl, bridges,
	)

	if err != nil || len(result) != 1 {
		t.Fatalf("reconciliation failed: %v %+v", err, result)
	}

	if result[0].UUID != uuid ||
		result[0].LUID != luid ||
		result[0].BDF != "03:00.0" ||
		len(result[0].Providers) != 4 {

		t.Fatalf("incorrect binding: %+v", result[0])
	}
}

func TestRejectAmbiguousAndConflictingIdentity(t *testing.T) {

	cases := []string{
		"duplicate_luid",
		"duplicate_uuid",
		"duplicate_bridge",
		"duplicate_bdf",
		"duplicate_adl",
		"duplicate_adlx",
		"missing_bridge",
		"wrong_pci",
		"nonzero_domain",
		"adlx_conflict",
		"linked_adapter",
		"invalid_node_mask",
		"missing_adl",
	}

	for _, name := range cases {

		t.Run(name, func(t *testing.T) {

			const luid = "9d3c010000000000"

			v := []VulkanDevice{
				{
					UUID:      "GPU-test",
					LUID:      luid,
					LUIDValid: true,
					NodeMask:  1,
					VendorID:  0x1002,
				},
			}

			a := []ADLXDevice{
				{
					AdapterLUID: luid,
					LUIDValid:   true,
				},
			}

			p := []string{"03:00.0"}

			b := []Bridge{
				{
					LUID:          luid,
					BDF:           "03:00.0",
					PhysicalCount: 1,
					Source:        "D3DKMT",
				},
			}

			switch name {

			case "duplicate_luid":
				other := v[0]
				other.UUID = "GPU-other"
				v = append(v, other)

			case "duplicate_uuid":
				other := v[0]
				other.LUID = "aa01000000000000"
				v = append(v, other)

			case "duplicate_bridge":
				b = append(b, b[0])

			case "duplicate_bdf":
				other := b[0]
				other.LUID = "aa01000000000000"
				b = append(b, other)

			case "duplicate_adl":
				p = append(p, p[0])

			case "duplicate_adlx":
				a = append(a, a[0])

			case "missing_bridge":
				b = nil

			case "wrong_pci":
				v[0].PCIBusID = "0000:04:00.0"

			case "nonzero_domain":
				v[0].PCIBusID = "0001:03:00.0"

			case "adlx_conflict":
				a[0].PCIBusID = "04:00.0"

			case "linked_adapter":
				b[0].PhysicalCount = 2

			case "invalid_node_mask":
				v[0].NodeMask = 3

			case "missing_adl":
				p = nil
			}

			if result, err := ReconcileAMD(
				v, a, p, b,
			); err == nil {

				t.Fatalf(
					"ambiguous identity accepted: %+v",
					result,
				)
			}
		})
	}
}
