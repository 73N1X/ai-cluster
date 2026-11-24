package protocol

type VulkanPhysicalMatch struct {
	VulkanIndex int `json:"vulkan_index"`

	VulkanUUID string `json:"vulkan_uuid"`

	CUDAUUID string `json:"cuda_uuid,omitempty"`

	Status string `json:"status"`
}

func ReconcileVulkanCUDADevices(
	cuda []CUDADevice,
	vulkan []VulkanDevice,
) []VulkanPhysicalMatch {

	matches := make(
		[]VulkanPhysicalMatch,
		0,
		len(vulkan),
	)

	for _, vk := range vulkan {

		match := VulkanPhysicalMatch{
			VulkanIndex: vk.Index,
			VulkanUUID:  vk.UUID,
			Status:      "unmatched",
		}

		sameCount := 0
		unknownCount := 0
		conflict := false

		for _, cu := range cuda {

			identity := ComparePhysicalGPUIdentity(
				cu.PhysicalIdentity(),
				vk.PhysicalIdentity(),
			)

			switch identity {

			case GPUIdentitySame:

				sameCount++
				match.CUDAUUID = cu.UUID

			case GPUIdentityUnknown:

				unknownCount++

			case GPUIdentityConflict:

				conflict = true
			}
		}

		switch {

		case conflict || sameCount > 1:

			match.Status = "conflict"
			match.CUDAUUID = ""

		case sameCount == 1 && unknownCount == 0:

			match.Status = "matched"

		case unknownCount > 0:

			match.Status = "unknown"
			match.CUDAUUID = ""

		default:

			match.Status = "unmatched"
			match.CUDAUUID = ""
		}

		matches = append(matches, match)
	}

	return matches
}
