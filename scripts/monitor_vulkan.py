#!/usr/bin/env python3

import sqlite3
import json
import time

MIB = 1048576

def api_version(value):
    return (
        f"{(value >> 22) & 127}."
        f"{(value >> 12) & 1023}."
        f"{value & 4095}"
    )

types = {
    0: "OTHER",
    1: "INTEGRATED",
    2: "DISCRETE",
    3: "VIRTUAL",
    4: "CPU",
}

vendors = {
    0x1002: "AMD",
    0x10de: "NVIDIA",
    0x8086: "Intel",
    0x5143: "Qualcomm",
}

with sqlite3.connect(
    "file:data/cluster-test.db?mode=ro",
    uri=True,
) as db:

    print("AI CLUSTER - VULKAN DEVICE MONITOR")
    print("=" * 78)

    for payload, last_seen in db.execute("""
        SELECT payload, last_seen
        FROM nodes
        WHERE revoked = 0
        ORDER BY last_seen DESC
    """):

        node = json.loads(payload)
        compute = node.get("compute") or {}
        vulkan = compute.get("vulkan")
        online = time.time() - last_seen <= 20

        print()
        print("WORKER:", node.get("hostname"))
        print("STATUS:", "ONLINE" if online else "OFFLINE")
        print("VERSION:", node.get("version"))

        if not online:
            continue

        cuda = {
            d["uuid"].lower(): d
            for d in compute.get("cuda_devices") or []
        }

        print("CUDA DEVICES:", len(cuda))

        if vulkan is None:
            print("VULKAN: NOT REPORTED")
            continue

        print("VULKAN INITIALIZED:", vulkan.get("initialized"))
        print("INSTANCE API:", api_version(
            vulkan.get("instance_api_version", 0)
        ))

        if vulkan.get("error"):
            print("ERROR:", vulkan["error"])

        for device in vulkan.get("devices") or []:

            print("-" * 78)
            print("INDEX:", device.get("index"))
            print("NAME:", device.get("name"))
            print("TYPE:", types.get(device.get("device_type")))

            vendor = device.get("vendor_id", 0)

            print(
                "VENDOR:",
                vendors.get(vendor, "Unknown"),
                f"(0x{vendor:04x})",
            )

            print("DEVICE ID:", hex(device.get("device_id", 0)))
            print("UUID:", device.get("uuid"))
            print("DRIVER UUID:", device.get("driver_uuid"))
            print("LUID:", device.get("luid"))
            print("PCI:", device.get("pci_bus_id"))
            print("API:", api_version(device.get("api_version", 0)))
            print("DRIVER VERSION:", device.get("driver_version"))
            print("COMPUTE QUEUE:", device.get("compute_queue"))

            print(
                "DEVICE LOCAL:",
                round(device.get("device_local_bytes", 0)/MIB, 2),
                "MiB",
            )

            supported = device.get("memory_budget_supported")

            print("MEMORY BUDGET SUPPORTED:", supported)

            if supported:
                for label, field in (
                    ("BUDGET", "memory_budget_bytes"),
                    ("USAGE", "memory_usage_bytes"),
                    ("AVAILABLE BUDGET", "available_budget_bytes"),
                ):
                    print(
                        label + ":",
                        round(device.get(field, 0)/MIB, 2),
                        "MiB",
                    )

            uuid = (device.get("uuid") or "").lower()

            print(
                "CUDA UUID MATCH:",
                cuda[uuid]["name"] if uuid in cuda else "NONE",
            )

        print("=" * 78)
