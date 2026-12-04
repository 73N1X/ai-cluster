package modelmemorycatalog

import (
	"crypto/ed25519"
	"strings"
	"testing"
)

func TestMemoryCatalogStateTransition(t *testing.T) {

	previous := State{
		Sequence: 2,
		SHA256:   strings.Repeat("a", 64),
	}

	cases := []struct {
		name     string
		next     State
		accepted bool
	}{
		{
			"same catalog",
			previous,
			true,
		},
		{
			"new catalog",
			State{3, strings.Repeat("b", 64)},
			true,
		},
		{
			"downgrade",
			State{1, strings.Repeat("b", 64)},
			false,
		},
		{
			"conflicting sequence",
			State{2, strings.Repeat("c", 64)},
			false,
		},
		{
			"zero sequence",
			State{0, strings.Repeat("a", 64)},
			false,
		},
		{
			"invalid digest",
			State{3, "invalid"},
			false,
		},
	}

	for _, c := range cases {

		t.Run(c.name, func(t *testing.T) {

			err := CheckTransition(
				&previous, c.next,
			)

			if (err == nil) != c.accepted {

				t.Fatalf(
					"accepted=%t error=%v",
					c.accepted, err,
				)
			}
		})
	}

	if err := CheckTransition(
		nil, previous,
	); err != nil {

		t.Fatal(err)
	}

	if err := CheckTransition(
		&State{}, previous,
	); err == nil {

		t.Fatal("invalid previous state accepted")
	}
}

func TestVerifiedMemoryCatalogState(t *testing.T) {

	models, catalog := fixtures()

	public, private, err :=
		ed25519.GenerateKey(nil)

	if err != nil {
		t.Fatal(err)
	}

	raw := signedEnvelope(
		t, catalog, private, signatureDomain,
	)

	_, first, err := VerifyWithState(
		raw, public, "dev", models,
	)

	if err != nil {
		t.Fatal(err)
	}

	_, second, err := VerifyWithState(
		raw, public, "dev", models,
	)

	if err != nil || first != second {

		t.Fatal("unstable catalog state")
	}

	catalog.Profiles[0].
		MemoryProfile.KVBytesPerToken++

	changed := signedEnvelope(
		t, catalog, private, signatureDomain,
	)

	_, third, err := VerifyWithState(
		changed, public, "dev", models,
	)

	if err != nil {
		t.Fatal(err)
	}

	if first.SHA256 == third.SHA256 {

		t.Fatal("modified payload retained digest")
	}

	if err := CheckTransition(
		&first, third,
	); err == nil {

		t.Fatal("conflicting signed catalog accepted")
	}

	catalog.Sequence++

	updated := signedEnvelope(
		t, catalog, private, signatureDomain,
	)

	_, fourth, err := VerifyWithState(
		updated, public, "dev", models,
	)

	if err != nil {
		t.Fatal(err)
	}

	if err := CheckTransition(
		&first, fourth,
	); err != nil {

		t.Fatal(err)
	}
}
