package identity

import (
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
)

var bdfPattern = regexp.MustCompile(
	`^[0-9a-f]{2}:[01][0-9a-f]\.[0-7]$`,
)

func ParseLUID(value string) ([8]byte, error) {

	var result [8]byte

	if len(value) != 16 {
		return result, fmt.Errorf("invalid LUID length")
	}

	decoded, err := hex.DecodeString(value)

	if err != nil {
		return result, fmt.Errorf("invalid LUID: %w", err)
	}

	copy(result[:], decoded)

	if result == ([8]byte{}) {
		return result, fmt.Errorf("zero LUID rejected")
	}

	return result, nil
}

func CanonicalLUID(value string) string {

	parsed, err := ParseLUID(value)

	if err != nil {
		return ""
	}

	return hex.EncodeToString(parsed[:])
}

func FormatBDF(bus, device, function uint32) (string, error) {

	if bus > 255 || device > 31 || function > 7 {
		return "", fmt.Errorf("invalid PCI address")
	}

	if bus == 0 && device == 0 && function == 0 {
		return "", fmt.Errorf("default zero PCI address rejected")
	}

	return fmt.Sprintf(
		"%02x:%02x.%x",
		bus, device, function,
	), nil
}

func CanonicalBDF(value string) string {

	value = strings.ToLower(strings.TrimSpace(value))

	if !bdfPattern.MatchString(value) ||
		value == "00:00.0" {
		return ""
	}

	return value
}

type VulkanDevice struct {
	UUID      string `json:"uuid"`
	LUID      string `json:"luid"`
	LUIDValid bool   `json:"luid_valid"`
	NodeMask  uint32 `json:"node_mask"`
	VendorID  uint32 `json:"vendor_id"`
	DeviceID  uint32 `json:"device_id"`
	Name      string `json:"name"`
	PCIBusID  string `json:"pci_bus_id"`
}

type ADLXDevice struct {
	AdapterLUID string `json:"adapter_luid"`
	LUIDValid   bool   `json:"luid_valid"`
	PCIBusID    string `json:"pci_bus_id"`
}

type Bridge struct {
	LUID          string `json:"adapter_luid"`
	BDF           string `json:"pci_bdf"`
	PhysicalCount uint32 `json:"physical_adapter_count"`
	Source        string `json:"source"`
}

type Binding struct {
	UUID      string   `json:"uuid"`
	LUID      string   `json:"adapter_luid"`
	BDF       string   `json:"pci_bdf"`
	VendorID  uint32   `json:"vendor_id"`
	DeviceID  uint32   `json:"device_id"`
	NodeMask  uint32   `json:"node_mask"`
	Providers []string `json:"providers"`
}
