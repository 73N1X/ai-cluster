package protocol

import "testing"

func TestGPUResourceGroupCanonicalIdentity(t *testing.T) {

	first := []string{
		"pci/0000:01:00.0",
		"pci/0000:02:00.0",
	}

	second := []string{
		"pci/0000:02:00.0",
		"pci/0000:01:00.0",
	}

	a, err := GPUResourceGroupKey(first)

	if err != nil {
		t.Fatal(err)
	}

	b, err := GPUResourceGroupKey(second)

	if err != nil {
		t.Fatal(err)
	}

	if a != b {
		t.Fatal("Group identity depends on ordering")
	}

	if second[0] != "pci/0000:02:00.0" {
		t.Fatal("Original resource order modified")
	}

	single, err := GPUResourceGroupKey(first[:1])

	if err != nil || single != first[0] {
		t.Fatal("Single GPU compatibility lost")
	}
}

func TestGPUResourceGroupOverlap(t *testing.T) {

	a := "pci/0000:01:00.0"
	b := "pci/0000:02:00.0"
	c := "pci/0000:03:00.0"

	cases := []struct {
		name     string
		first    []string
		second   []string
		conflict bool
	}{
		{
			"group versus member",
			[]string{a, b},
			[]string{b},
			true,
		},
		{
			"partially overlapping groups",
			[]string{a, b},
			[]string{b, c},
			true,
		},
		{
			"independent GPU",
			[]string{a, b},
			[]string{c},
			false,
		},
		{
			"legacy global reservation",
			[]string{a, b},
			nil,
			true,
		},
		{
			"global versus global",
			nil,
			nil,
			true,
		},
	}

	for _, test := range cases {

		t.Run(test.name, func(t *testing.T) {

			actual := GPUResourceGroupsOverlap(
				test.first,
				test.second,
			)

			if actual != test.conflict {
				t.Fatal("Unexpected reservation conflict")
			}
		})
	}
}

func TestGPUResourceGroupInvalidIdentity(t *testing.T) {

	for _, group := range [][]string{
		nil,
		{"pci/0000:01:00.0", "pci/0000:01:00.0"},
		{"invalid"},
		{"group/invalid"},
	} {

		if _, err := GPUResourceGroupKey(group); err == nil {

			t.Fatal("Invalid GPU group accepted")
		}
	}
}
