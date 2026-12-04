package protocol

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var vulkanExecutionLUIDPattern = regexp.MustCompile(
	`^luid/([0-9a-f]{16})/([1-9][0-9]{0,9})$`,
)

// VulkanExecutionIdentity identifies the physical adapter
// using PCI when available, otherwise a valid Windows LUID.
func VulkanExecutionIdentity(
	identity PhysicalGPUIdentity,
) (string, bool) {

	if identity.PCIBusID != "" {

		if !physicalPCIPattern.MatchString(identity.PCIBusID) {
			return "", false
		}

		return strings.ToLower(identity.PCIBusID), true
	}

	if !validPhysicalLUID(identity) {
		return "", false
	}

	return fmt.Sprintf(
		"luid/%s/%d",
		strings.ToLower(identity.LUID),
		identity.NodeMask,
	), true
}

func ValidVulkanExecutionIdentity(value string) bool {

	if physicalPCIPattern.MatchString(value) {
		return true
	}

	matches := vulkanExecutionLUIDPattern.FindStringSubmatch(
		strings.ToLower(value),
	)

	if len(matches) != 3 ||
		matches[1] == "0000000000000000" {

		return false
	}

	mask, err := strconv.ParseUint(matches[2], 10, 32)

	return err == nil && mask != 0
}

// UniqueVulkanExecutionIdentity rejects duplicate UUIDs,
// physical aliases and contradictory adapter identities.
func UniqueVulkanExecutionIdentity(
	selected VulkanDevice,
	devices []VulkanDevice,
) bool {

	if !ValidInferenceGPUUUID(selected.UUID) {
		return false
	}

	identity := selected.PhysicalIdentity()

	if _, valid := VulkanExecutionIdentity(identity); !valid {
		return false
	}

	matches := 0

	for _, other := range devices {

		comparison := ComparePhysicalGPUIdentity(
			identity,
			other.PhysicalIdentity(),
		)

		if strings.EqualFold(selected.UUID, other.UUID) {

			if selected.Index != other.Index ||
				comparison != GPUIdentitySame {

				return false
			}

			matches++
			continue
		}

		if comparison == GPUIdentitySame ||
			comparison == GPUIdentityConflict {

			return false
		}
	}

	return matches == 1
}
