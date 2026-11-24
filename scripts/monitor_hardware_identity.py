#!/usr/bin/env python3

import sqlite3
import json
import time

from pathlib import Path

DB = Path(
    "/opt/ai-cluster/data/cluster-test.db"
)

connection = sqlite3.connect(
    f"file:{DB}?mode=ro",
    uri=True,
)

rows = connection.execute("""
    SELECT payload, last_seen
    FROM nodes
    WHERE revoked = 0
    ORDER BY last_seen DESC
""").fetchall()

def mib(value):
    return round((value or 0) / 1048576, 2)

def vk_version(value):
    return (
        f"{value >> 22 & 127}."
        f"{value >> 12 & 1023}."
        f"{value & 4095}"
    )

print("=" * 78)
print("AI CLUSTER - REMOTE HARDWARE IDENTITY")
print("=" * 78)

for payload, last_seen in rows:

    node = json.loads(payload)

    online = time.time() - last_seen <= 20

    compute = node.get("compute") or {}
    capabilities = node.get("capabilities") or {}

    print()
    print("-" * 78)
    print("WORKER:", node.get("hostname"))
    print("VERSION:", node.get("version"))
    print("STATUS:", "ONLINE" if online else "OFFLINE")

    print("Native Vulkan:",
          capabilities.get("native_vulkan_probe", False))

    print("Multi Runtime:",
          capabilities.get("multi_runtime_registry", False))

    print("Multi Backend:",
          capabilities.get("multi_backend_inference", False))

    if not online:
        print("Hardware measurements are historical")

    print()
    print("CUDA")
    print("Initialized:", compute.get("cuda_initialized"))
    print("Driver API:", compute.get("cuda_driver_api"))

    for gpu in compute.get("cuda_devices") or []:

        print("  GPU:", gpu.get("name"))
        print("  UUID:", gpu.get("uuid"))
        print("  PCI:", gpu.get("pci_bus_id", "UNKNOWN"))
        print("  LUID:", gpu.get("luid", "UNKNOWN"))
        print("  MASK:", gpu.get("node_mask"))
        print("  VRAM:", mib(gpu.get("memory_bytes")), "MiB")
        print()

    print("VULKAN")

    vulkan = compute.get("vulkan")

    if vulkan is None:
        print("  Telemetry unavailable")
        continue

    print("Initialized:", vulkan.get("initialized"))

    print("Instance API:",
          vk_version(vulkan.get("instance_api_version", 0)))

    if vulkan.get("error"):
        print("ERROR:", vulkan["error"])

    for gpu in vulkan.get("devices") or []:

        print()
        print("  GPU:", gpu.get("name"))
        print("  INDEX:", gpu.get("index"))
        print("  UUID:", gpu.get("uuid"))
        print("  PCI:", gpu.get("pci_bus_id", "UNKNOWN"))
        print("  LUID:", gpu.get("luid", "UNKNOWN"))
        print("  MASK:", gpu.get("node_mask"))
        print("  DRIVER UUID:", gpu.get("driver_uuid"))

        print("  API:",
              vk_version(gpu.get("api_version", 0)))

        print("  16-bit storage:",
              gpu.get("storage_buffer_16bit_access"))

        print("  COMPUTE:", gpu.get("compute_queue"))

        print("  VRAM:",
              mib(gpu.get("device_local_bytes")), "MiB")

        print("  BUDGET:",
              mib(gpu.get("memory_budget_bytes")), "MiB")

        print("  AVAILABLE BUDGET:",
              mib(gpu.get("available_budget_bytes")), "MiB")

    print()
    print("PHYSICAL GPU RECONCILIATION")

    for match in compute.get("physical_gpu_matches") or []:

        print("  Vulkan index:", match.get("vulkan_index"))
        print("  Vulkan UUID:", match.get("vulkan_uuid"))
        print("  CUDA UUID:", match.get("cuda_uuid", "NONE"))
        print("  MATCH:", match.get("status"))
        print()

print("=" * 78)

connection.close()
