package main

import (
	"ai-cluster/ipc"
	"ai-cluster/protocol"
	"testing"
	"time"
)

func TestAMDLiveLUIDIdentity(t *testing.T) {

	now := time.Now().UTC()

	device := protocol.VulkanDevice{
		UUID:      "GPU-amd-test",
		VendorID:  0x1002,
		LUID:      "0102030405060708",
		LUIDValid: true,
		NodeMask:  1,
	}

	sample := ipc.GPUSensors{
		Source:       "ADLX",
		AdapterLUID:  device.LUID,
		MeasuredAt:   now.Format(time.RFC3339Nano),
		TemperatureC: sensorPtr(55.0),
	}

	match := func(
		devices []protocol.VulkanDevice,
		samples []ipc.GPUSensors,
	) *ipc.GPUSensors {

		return matchAMDLiveSensors(
			device.UUID,
			devices,
			samples,
			now,
		)
	}

	devices := []protocol.VulkanDevice{device}
	samples := []ipc.GPUSensors{sample}

	found := match(devices, samples)

	if found == nil ||
		found.UUID != device.UUID ||
		found.TemperatureC == nil ||
		*found.TemperatureC != 55 {

		t.Fatal("valid LUID association rejected")
	}

	if sample.UUID != "" {
		t.Fatal("original sample modified")
	}

	if match(
		devices,
		[]ipc.GPUSensors{sample, sample},
	) != nil {

		t.Fatal("duplicate sensor identity accepted")
	}

	duplicate := device
	duplicate.UUID = "GPU-other"

	if match(
		[]protocol.VulkanDevice{device, duplicate},
		samples,
	) != nil {

		t.Fatal("duplicate adapter LUID accepted")
	}

	stale := sample

	stale.MeasuredAt = now.Add(
		-liveSensorMaxAge - time.Second,
	).Format(time.RFC3339Nano)

	if match(
		devices,
		[]ipc.GPUSensors{stale},
	) != nil {

		t.Fatal("expired measurement accepted")
	}

	device.PCIBusID = "0000:03:00.0"

	conflict := sample
	conflict.PCIBusID = "03:00.0"
	conflict.AdapterLUID = "0807060504030201"

	if match(
		[]protocol.VulkanDevice{device},
		[]ipc.GPUSensors{conflict},
	) != nil {

		t.Fatal("conflicting LUID accepted")
	}

	wrongPCI := sample
	wrongPCI.PCIBusID = "04:00.0"

	if match(
		[]protocol.VulkanDevice{device},
		[]ipc.GPUSensors{wrongPCI},
	) != nil {

		t.Fatal("conflicting PCI accepted")
	}

	legacy := sample
	legacy.AdapterLUID = ""
	legacy.PCIBusID = "03:00.0"

	if match(
		[]protocol.VulkanDevice{device},
		[]ipc.GPUSensors{legacy},
	) == nil {

		t.Fatal("valid legacy PCI association rejected")
	}
}

func TestADLXThermalRecoveryLUIDOnly(t *testing.T) {

	config := defaultAdaptivePolicy()

	hot := ipc.GPUSensors{
		Source:      "ADLX",
		AdapterLUID: "0102030405060708",
		HotspotC:    sensorPtr(config.HotspotHigh + 1),
	}

	var tracker thermalRecoveryTracker

	if tracker.observe(
		[]ipc.GPUSensors{hot},
		config,
		false,
	) {

		t.Fatal("hot GPU considered recovered")
	}

	cool := hot
	cool.HotspotC = sensorPtr(config.HotspotLow - 1)

	if tracker.observe(nil, config, true) {

		t.Fatal("missing hot GPU considered recovered")
	}

	other := cool
	other.AdapterLUID = "0807060504030201"

	if tracker.observe(
		[]ipc.GPUSensors{other},
		config,
		true,
	) {

		t.Fatal("different GPU allowed recovery")
	}

	if tracker.observe(
		[]ipc.GPUSensors{cool, cool},
		config,
		true,
	) {

		t.Fatal("ambiguous GPU allowed recovery")
	}

	if !tracker.observe(
		[]ipc.GPUSensors{cool},
		config,
		true,
	) {

		t.Fatal("identified cool GPU could not recover")
	}
}
