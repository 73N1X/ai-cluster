package protocol

import "fmt"

const distributedSplitScale uint64 = 10000

// This is an experimental reservation estimate using the
// existing legacy overhead policy. It is not a measured
// memory profile for recurrent or hybrid architectures.
func DistributedSplitRequirements(
	modelBytes uint64,
	contextTokens int,
	coordinatorShare uint32,
) (uint64, uint64, error) {

	legacy, err := DistributedInferenceRequiredBytes(
		modelBytes,
		contextTokens,
	)

	if err != nil {
		return 0, 0, err
	}

	// Zero preserves the original 50/50 wire contract.
	if coordinatorShare == 0 {

		return legacy, legacy, nil
	}

	if coordinatorShare >= uint32(distributedSplitScale) {

		return 0, 0, fmt.Errorf(
			"invalid distributed split weight",
		)
	}

	overhead := legacy -
		(modelBytes/2 + modelBytes%2)

	share := uint64(coordinatorShare)

	localBytes :=
		(modelBytes*share +
			distributedSplitScale - 1) /
			distributedSplitScale

	remoteBytes :=
		(modelBytes*(distributedSplitScale-share) +
			distributedSplitScale - 1) /
			distributedSplitScale

	return localBytes + overhead,
		remoteBytes + overhead,
		nil
}

func ChooseDistributedSplit(
	modelBytes uint64,
	contextTokens int,
	coordinatorFree uint64,
	participantFree uint64,
) (uint32, uint64, uint64, error) {

	const maxBytes uint64 = 16 << 40

	legacy, err := DistributedInferenceRequiredBytes(
		modelBytes,
		contextTokens,
	)

	if err != nil {
		return 0, 0, 0, err
	}

	if coordinatorFree > maxBytes ||
		participantFree > maxBytes {

		return 0, 0, 0, fmt.Errorf(
			"invalid distributed memory capacity",
		)
	}

	overhead := legacy -
		(modelBytes/2 + modelBytes%2)

	if coordinatorFree <= overhead ||
		participantFree <= overhead {

		return 0, 0, 0, fmt.Errorf(
			"insufficient distributed overhead capacity",
		)
	}

	localBudget := coordinatorFree - overhead

	remoteBudget := participantFree - overhead

	if localBudget+remoteBudget < modelBytes {

		return 0, 0, 0, fmt.Errorf(
			"insufficient combined model memory",
		)
	}

	maxLocal := min(
		distributedSplitScale-1,
		localBudget*distributedSplitScale/modelBytes,
	)

	maxRemote := min(
		distributedSplitScale-1,
		remoteBudget*distributedSplitScale/modelBytes,
	)

	if maxLocal == 0 || maxRemote == 0 {

		return 0, 0, 0, fmt.Errorf(
			"distributed device cannot hold a positive share",
		)
	}

	lower := distributedSplitScale - maxRemote

	upper := maxLocal

	if lower > upper {

		return 0, 0, 0, fmt.Errorf(
			"no feasible distributed split",
		)
	}

	target :=
		localBudget * distributedSplitScale /
			(localBudget + remoteBudget)

	target = max(lower, min(target, upper))

	local, remote, err := DistributedSplitRequirements(
		modelBytes,
		contextTokens,
		uint32(target),
	)

	if err != nil {
		return 0, 0, 0, err
	}

	if local > coordinatorFree ||
		remote > participantFree {

		return 0, 0, 0, fmt.Errorf(
			"distributed allocation exceeds capacity",
		)
	}

	return uint32(target), local, remote, nil
}
