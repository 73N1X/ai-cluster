#!/usr/bin/env python3

import json
import sqlite3
import time
import urllib.request
import urllib.error

from pathlib import Path

BASE = Path("/opt/ai-cluster")
MASTER = "http://127.0.0.1:8091"

WORKER = "d0c94b2bef3598bd74ab1288d0f08a98"
GPU = "GPU-95541b22-41e6-6c9b-51c8-f97f3cdb4b26"

RUNTIME = "llama-b12674-vulkan-win-amd64"
MODEL = "qwen2.5-coder-7b-instruct-q4_k_m"

config = {}

for line in (BASE / "config/master-test.env").read_text().splitlines():
    if "=" in line and not line.startswith("#"):
        key, value = line.split("=", 1)
        config[key] = value.strip().strip('"')

with sqlite3.connect(
    f"file:{BASE}/data/cluster-test.db?mode=ro",
    uri=True,
) as db:

    row = db.execute("""
        SELECT payload, last_seen
        FROM nodes
        WHERE id = ? AND revoked = 0
    """, (WORKER,)).fetchone()

    assert row, "Worker unavailable"
    assert time.time() - row[1] <= 20, "Worker offline"

    node = json.loads(row[0])

    active = db.execute("""
        SELECT COUNT(*) FROM jobs
        WHERE status IN ('queued', 'dispatched', 'running')
        AND (worker_id = ? OR target_node_id = ?)
    """, (WORKER, WORKER)).fetchone()[0]

    assert active == 0, "Worker busy"

caps = node.get("capabilities") or {}
compute = node.get("compute") or {}

assert node["version"] == "0.5.13-dev"
assert caps.get("multi_backend_inference")
assert caps.get("native_vulkan_probe")
assert caps.get("gpu_selection")
assert (node.get("network") or {}).get("connected")

assert any(
    r["id"] == RUNTIME
    and r.get("backend") == "Vulkan"
    and r.get("ready")
    for r in compute.get("runtimes", [])
), "Vulkan runtime not ready"

assert any(
    m["model_id"] == MODEL
    and m.get("installed")
    and m.get("verified")
    for m in compute.get("models", [])
), "Model not verified"

devices = (compute.get("vulkan") or {}).get("devices", [])

matches = [
    d for d in devices
    if d.get("uuid", "").lower() == GPU.lower()
]

assert len(matches) == 1

device = matches[0]

assert device.get("pci_bus_id") == "0000:01:00.0"

print("WORKER:", node["hostname"])
print("VERSION:", node["version"])
print("BACKEND: Vulkan")
print("RUNTIME:", RUNTIME)
print("GPU:", device["name"])
print("UUID:", GPU)
print("PCI:", device["pci_bus_id"])
print("MODEL:", MODEL)

payload = {
    "worker_id": WORKER,
    "model_id": MODEL,
    "inference": {
        "backend": "Vulkan",
        "runtime_id": RUNTIME,
        "gpu_uuid": GPU,
        "prompt": (
            "Write a thread-safe counter in Go using sync.Mutex. "
            "Include Increment and Value methods. "
            "Return only Go code."
        ),
        "context_tokens": 1024,
        "max_tokens": 512,
        "temperature": 0.0,
    },
}

request = urllib.request.Request(
    MASTER + "/api/v1/admin/jobs/inference",
    data=json.dumps(payload).encode(),
    headers={
        "Authorization": "Bearer " + config["CLUSTER_TOKEN"],
        "Content-Type": "application/json",
    },
    method="POST",
)

try:
    with urllib.request.urlopen(request, timeout=15) as response:
        job = json.load(response)

except urllib.error.HTTPError as error:
    print("HTTP:", error.code)
    print(error.read(4096).decode())
    raise SystemExit(1)

print(json.dumps(job, indent=2))

print("===== FIRST VULKAN INFERENCE SUBMITTED =====")
