package protocol

import (
	"strings"
)

const MaxGPUResourcesPerWorker = 32

// PhysicalGPUResourceID identifies a PCI device within
// a single Worker, independently of its execution backend.
func PhysicalGPUResourceID(
	identity PhysicalGPUIdentity,
) (string, bool) {

	pci := strings.ToLower(identity.PCIBusID)

	if !physicalPCIPattern.MatchString(pci) {
		return "", false
	}

	return "pci/" + pci, true
}

func ValidGPUResourceID(value string) bool {

	if !strings.HasPrefix(value, "pci/") {
		return false
	}

	pci := strings.TrimPrefix(value, "pci/")

	return pci == strings.ToLower(pci) &&
		physicalPCIPattern.MatchString(pci)
}
