package protocol

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
)

// CanonicalGPUResourceGroup validates and sorts physical
// resource identities without modifying the input slice.
func CanonicalGPUResourceGroup(
	resources []string,
) ([]string, error) {

	if len(resources) == 0 ||
		len(resources) > MaxInferenceShardDevices {

		return nil, fmt.Errorf(
			"invalid GPU resource group size",
		)
	}

	canonical := append(
		[]string(nil), resources...,
	)

	sort.Strings(canonical)

	for i, resource := range canonical {

		if !ValidGPUResourceID(resource) {
			return nil, fmt.Errorf(
				"invalid physical GPU resource",
			)
		}

		if i > 0 &&
			canonical[i-1] == resource {

			return nil, fmt.Errorf(
				"duplicate physical GPU resource",
			)
		}
	}

	return canonical, nil
}

// GPUResourceGroupKey is an internal engine registry
// identity, not a physical GPU reservation.
func GPUResourceGroupKey(
	resources []string,
) (string, error) {

	canonical, err :=
		CanonicalGPUResourceGroup(resources)

	if err != nil {
		return "", err
	}

	if len(canonical) == 1 {
		return canonical[0], nil
	}

	digest := sha256.Sum256(
		[]byte(strings.Join(canonical, "\n")),
	)

	return "group/" +
		hex.EncodeToString(digest[:]), nil
}

// GPUResourceGroupsOverlap checks whether two groups
// reference at least one common physical resource.
// Callers must validate both groups beforehand.
func GPUResourceGroupsOverlap(
	first, second []string,
) bool {

	// Empty resources represent legacy Worker-wide
	// exclusive execution.
	if len(first) == 0 || len(second) == 0 {
		return true
	}

	for _, a := range first {

		for _, b := range second {

			if a == b {
				return true
			}
		}
	}

	return false
}
