package protocol

import (
	"regexp"
	"strings"
)

type GPUIdentityMatch uint8

const (
	GPUIdentityUnknown GPUIdentityMatch = iota
	GPUIdentitySame
	GPUIdentityDifferent
	GPUIdentityConflict
)

type PhysicalGPUIdentity struct {
	UUID string

	LUID      string
	LUIDValid bool
	NodeMask  uint32

	PCIBusID string
}

var physicalLUIDPattern = regexp.MustCompile(
	`(?i)^[0-9a-f]{16}$`,
)

var physicalPCIPattern = regexp.MustCompile(
	`(?i)^[0-9a-f]{4}:[0-9a-f]{2}:[01][0-9a-f]\.[0-7]$`,
)

func validPhysicalLUID(
	identity PhysicalGPUIdentity,
) bool {

	return identity.LUIDValid &&
		identity.NodeMask != 0 &&
		identity.LUID != "0000000000000000" &&
		physicalLUIDPattern.MatchString(identity.LUID)
}

func ComparePhysicalGPUIdentity(
	first PhysicalGPUIdentity,
	second PhysicalGPUIdentity,
) GPUIdentityMatch {

	same := false
	different := false

	if validPhysicalLUID(first) &&
		validPhysicalLUID(second) {

		if strings.EqualFold(first.LUID, second.LUID) &&
			first.NodeMask == second.NodeMask {

			same = true

		} else {

			different = true
		}
	}

	if physicalPCIPattern.MatchString(first.PCIBusID) &&
		physicalPCIPattern.MatchString(second.PCIBusID) {

		if strings.EqualFold(
			first.PCIBusID,
			second.PCIBusID,
		) {

			same = true

		} else {

			different = true
		}
	}

	switch {

	case same && different:
		return GPUIdentityConflict

	case same:
		return GPUIdentitySame

	case different:
		return GPUIdentityDifferent

	default:
		return GPUIdentityUnknown
	}
}

func (d CUDADevice) PhysicalIdentity() PhysicalGPUIdentity {

	return PhysicalGPUIdentity{
		UUID:      d.UUID,
		LUID:      d.LUID,
		LUIDValid: d.LUIDValid,
		NodeMask:  d.NodeMask,
		PCIBusID:  d.PCIBusID,
	}
}

func (d VulkanDevice) PhysicalIdentity() PhysicalGPUIdentity {

	return PhysicalGPUIdentity{
		UUID:      d.UUID,
		LUID:      d.LUID,
		LUIDValid: d.LUIDValid,
		NodeMask:  d.NodeMask,
		PCIBusID:  d.PCIBusID,
	}
}
