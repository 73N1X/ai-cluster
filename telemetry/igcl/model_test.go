package igcl

import (
	"encoding/binary"
	"math"
	"testing"
)

func TestCounterRate(t *testing.T) {

	previous := measurement{Value: 100, Valid: true}
	current := measurement{Value: 160, Valid: true}

	rate := counterRate(previous, current, 2)

	if !rate.Valid || rate.Value != 30 {

		t.Fatal("incorrect counter rate", rate)
	}

	zero := counterRate(previous, previous, 2)

	if !zero.Valid || zero.Value != 0 {

		t.Fatal("valid zero rejected")
	}

	for _, seconds := range []float64{
		-1, 0, 0.001, 11,
		math.NaN(),
		math.Inf(1),
	} {

		if counterRate(
			previous,
			current,
			seconds,
		).Valid {

			t.Fatal("invalid interval accepted", seconds)
		}
	}

	if counterRate(
		current,
		previous,
		2,
	).Valid {

		t.Fatal("counter reset accepted")
	}

	if counterRate(
		measurement{},
		current,
		2,
	).Valid {

		t.Fatal("missing previous counter accepted")
	}
}

func TestNativeItem(t *testing.T) {

	raw := make([]byte, abiItemSize)

	raw[offItemSupported] = 1

	binary.LittleEndian.PutUint32(
		raw[offItemUnits:],
		unitCelsius,
	)

	binary.LittleEndian.PutUint32(
		raw[offItemType:],
		typeDOUBLE,
	)

	binary.LittleEndian.PutUint64(
		raw[offItemValue:],
		math.Float64bits(52.5),
	)

	value := item(raw, 0, unitCelsius)

	if !value.Valid || value.Value != 52.5 {

		t.Fatal("incorrect native decoding", value)
	}

	if item(raw, 0, unitVolts).Valid {

		t.Fatal("incorrect unit accepted")
	}

	raw[offItemSupported] = 0

	if item(raw, 0, unitCelsius).Valid {

		t.Fatal("unsupported sensor accepted")
	}
}
