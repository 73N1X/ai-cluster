package telemetry

import (
	"math"
	"testing"
)

func TestCatalogValidation(t *testing.T) {
	cases := []struct {
		id    string
		value float64
		valid bool
	}{
		{GPUVoltage, 0.725, true},
		{GPUMemoryTemperature, 66, true},
		{GPUUtilization, 0, true},
		{GPUFanRPM, 0, true},
		{GPUUtilization, 101, false},
		{GPUVoltage, 725, false},
		{GPUMemoryTemperature, 500, false},
		{GPUVoltage, math.NaN(), false},
		{GPUVoltage, math.Inf(1), false},
		{"unknown.sensor", 10, false},
	}

	for _, c := range cases {
		if _, ok := NewReading(c.id, c.value); ok != c.valid {
			t.Fatalf("unexpected validation: %+v", c)
		}
	}
}

func TestCatalogDuplicate(t *testing.T) {
	r := Append(nil, GPUVoltage, 0.725)
	r = Append(r, GPUVoltage, 1.2)

	if len(r) != 1 || r[0].Value != 0.725 {
		t.Fatal("duplicate sensor accepted")
	}
}
