package main

func selectPhysicalInferenceCandidates(
	candidates []inferenceCandidate,
) []inferenceCandidate {

	physical := make(
		map[string]inferenceCandidate,
	)

	for _, candidate := range candidates {

		if candidate.PhysicalKey == "" {
			continue
		}

		current, exists := physical[candidate.PhysicalKey]

		if !exists ||
			betterInferenceCandidate(
				candidate, current,
			) {

			physical[candidate.PhysicalKey] =
				candidate
		}
	}

	result := make(
		[]inferenceCandidate,
		0,
		len(physical),
	)

	for _, candidate := range physical {
		result = append(result, candidate)
	}

	return result
}

func selectBestInferenceCandidate(
	candidates []inferenceCandidate,
) (inferenceCandidate, bool) {

	var selected inferenceCandidate
	found := false

	for _, candidate := range selectPhysicalInferenceCandidates(candidates) {

		if !found ||
			betterInferenceCandidate(
				candidate, selected,
			) {

			selected = candidate
			found = true
		}
	}

	return selected, found
}
