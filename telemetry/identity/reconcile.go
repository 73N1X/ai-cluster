package identity

import (
	"fmt"
	"strings"
)

// ReconcileAMD is an experimental inventory reconciliation.
// It does not generate scheduler IDs or persistent hardware IDs.
//
// All inputs must originate from the same machine and boot session.
// Unresolved or ambiguous AMD inventories fail closed.
func ReconcileAMD(
	vulkan []VulkanDevice,
	adlx []ADLXDevice,
	adlBDFs []string,
	bridges []Bridge,
) ([]Binding, error) {

	const amdVendor = 0x1002

	luidCounts := make(map[string]int)
	uuidCounts := make(map[string]int)
	bridgeByLUID := make(map[string]Bridge)
	bdfCounts := make(map[string]int)
	adlxByLUID := make(map[string]ADLXDevice)
	adlCounts := make(map[string]int)

	for _, device := range vulkan {

		uuid := strings.ToLower(
			strings.TrimSpace(device.UUID),
		)

		if uuid != "" {
			uuidCounts[uuid]++
		}

		if device.LUIDValid {

			luid := CanonicalLUID(device.LUID)

			if luid != "" {
				luidCounts[luid]++
			}
		}
	}

	for _, bridge := range bridges {

		luid := CanonicalLUID(bridge.LUID)
		bdf := CanonicalBDF(bridge.BDF)

		if luid == "" || bdf == "" ||
			bridge.PhysicalCount != 1 ||
			bridge.Source != "D3DKMT" {
			return nil, fmt.Errorf("invalid native bridge")
		}

		if _, exists := bridgeByLUID[luid]; exists {
			return nil, fmt.Errorf(
				"duplicate bridge LUID: %s", luid,
			)
		}

		bridge.LUID = luid
		bridge.BDF = bdf

		bridgeByLUID[luid] = bridge

		bdfCounts[bdf]++
	}

	for _, device := range adlx {

		luid := CanonicalLUID(device.AdapterLUID)

		if !device.LUIDValid || luid == "" {
			return nil, fmt.Errorf("invalid ADLX identity")
		}

		if _, exists := adlxByLUID[luid]; exists {
			return nil, fmt.Errorf(
				"duplicate ADLX LUID: %s", luid,
			)
		}

		adlxByLUID[luid] = device
	}

	for _, address := range adlBDFs {

		bdf := CanonicalBDF(address)

		if bdf == "" {
			return nil, fmt.Errorf("invalid ADL BDF")
		}

		adlCounts[bdf]++

		if adlCounts[bdf] != 1 {
			return nil, fmt.Errorf(
				"duplicate ADL group: %s", bdf,
			)
		}
	}

	result := make([]Binding, 0)

	for _, device := range vulkan {

		if device.VendorID != amdVendor {
			continue
		}

		uuid := strings.ToLower(
			strings.TrimSpace(device.UUID),
		)

		luid := CanonicalLUID(device.LUID)

		if uuid == "" || uuidCounts[uuid] != 1 {
			return nil, fmt.Errorf("ambiguous Vulkan UUID")
		}

		if !device.LUIDValid ||
			luid == "" ||
			luidCounts[luid] != 1 ||
			device.NodeMask != 1 {

			return nil, fmt.Errorf(
				"invalid or ambiguous Vulkan adapter: %s",
				device.UUID,
			)
		}

		bridge, ok := bridgeByLUID[luid]

		if !ok || bdfCounts[bridge.BDF] != 1 {
			return nil, fmt.Errorf(
				"missing or ambiguous D3DKMT bridge: %s",
				luid,
			)
		}

		if device.PCIBusID != "" {

			pci := strings.ToLower(device.PCIBusID)

			// Accept matching BDF or domain-zero PCI evidence.
			// Never silently discard a nonzero PCI domain.
			if pci != bridge.BDF &&
				pci != "0000:"+bridge.BDF &&
				pci != "00000000:"+bridge.BDF {

				return nil, fmt.Errorf(
					"conflicting Vulkan PCI identity",
				)
			}
		}

		amd, ok := adlxByLUID[luid]

		if !ok {
			return nil, fmt.Errorf(
				"ADLX LUID not found: %s", luid,
			)
		}

		if amd.PCIBusID != "" &&
			CanonicalBDF(amd.PCIBusID) != bridge.BDF {

			return nil, fmt.Errorf(
				"conflicting ADLX PCI identity",
			)
		}

		if adlCounts[bridge.BDF] != 1 {
			return nil, fmt.Errorf(
				"ADL group not found: %s", bridge.BDF,
			)
		}

		result = append(result, Binding{
			UUID:     device.UUID,
			LUID:     luid,
			BDF:      bridge.BDF,
			VendorID: device.VendorID,
			DeviceID: device.DeviceID,
			NodeMask: device.NodeMask,
			Providers: []string{
				"Vulkan", "ADLX", "D3DKMT", "ADL",
			},
		})
	}

	if len(result) == 0 ||
		len(result) != len(adlxByLUID) ||
		len(result) != len(adlCounts) {

		return nil, fmt.Errorf(
			"incomplete AMD inventory reconciliation",
		)
	}

	return result, nil
}
