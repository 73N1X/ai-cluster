package protocol

import (
	"encoding/json"
	"testing"
)

func TestDistributedWeightedLegacyCompatibility(
	t *testing.T,
) {

	model := uint64(4683073536)

	original, err :=
		DistributedInferenceRequiredBytes(model, 8192)

	if err != nil {
		t.Fatal(err)
	}

	local, remote, err :=
		DistributedSplitRequirements(model, 8192, 0)

	if err != nil ||
		local != original ||
		remote != original {

		t.Fatal("legacy split changed")
	}

	raw, err := json.Marshal(
		DistributedInferencePlan{},
	)

	if err != nil {
		t.Fatal(err)
	}

	var fields map[string]any

	if err := json.Unmarshal(
		raw, &fields,
	); err != nil {
		t.Fatal(err)
	}

	if _, exists := fields["coordinator_share_bps"]; exists {

		t.Fatal("legacy JSON contains new split field")
	}
}

func TestDistributedWeightedAsymmetricCapacity(
	t *testing.T,
) {

	const gib uint64 = 1024 * 1024 * 1024

	model := 19 * gib

	share, local, remote, err :=
		ChooseDistributedSplit(
			model,
			8192,
			16*gib,
			8*gib,
		)

	if err != nil {
		t.Fatal(err)
	}

	if share <= 5000 ||
		share >= 10000 ||
		local <= remote ||
		local > 16*gib ||
		remote > 8*gib {

		t.Fatalf(
			"unexpected allocation: %d %d %d",
			share, local, remote,
		)
	}

	t.Logf(
		"Synthetic allocation: coordinator=%d/10000 local=%.3f GiB remote=%.3f GiB",
		share,
		float64(local)/float64(gib),
		float64(remote)/float64(gib),
	)
}

func TestDistributedWeightedSymmetricCapacity(
	t *testing.T,
) {

	const gib uint64 = 1024 * 1024 * 1024

	share, local, remote, err :=
		ChooseDistributedSplit(
			7*gib,
			8192,
			12*gib,
			12*gib,
		)

	if err != nil ||
		share != 5000 ||
		local != remote {

		t.Fatal("symmetric allocation incorrect")
	}
}

func TestDistributedWeightedInsufficientCapacity(
	t *testing.T,
) {

	const gib uint64 = 1024 * 1024 * 1024

	_, _, _, err := ChooseDistributedSplit(
		19*gib,
		16384,
		16*gib,
		8*gib,
	)

	if err == nil {

		t.Fatal("insufficient capacity accepted")
	}
}

func TestDistributedWeightedInvalidInputs(
	t *testing.T,
) {

	for _, share := range []uint32{
		10000, 10001, 4294967295,
	} {

		if _, _, err :=
			DistributedSplitRequirements(
				1024*1024,
				8192,
				share,
			); err == nil {

			t.Fatalf(
				"invalid share accepted: %d",
				share,
			)
		}
	}

	if _, _, _, err := ChooseDistributedSplit(
		0, 8192, 1<<30, 1<<30,
	); err == nil {

		t.Fatal("zero model size accepted")
	}

	if _, _, _, err := ChooseDistributedSplit(
		1<<30, 8192, ^uint64(0), 1<<30,
	); err == nil {

		t.Fatal("oversized memory accepted")
	}
}
