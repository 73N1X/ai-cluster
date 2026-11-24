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

RUNTIME = "llama-b12674-vulkan-win-amd64"

SEQUENCE = 3

config = {}

for line in (
    BASE / "config/master-test.env"
).read_text().splitlines():

    if "=" in line and not line.startswith("#"):

        key, value = line.split("=", 1)

        config[key] = value.strip().strip('"')

token = config["CLUSTER_TOKEN"]

with sqlite3.connect(
    f"file:{BASE}/data/cluster-test.db?mode=ro",
    uri=True,
) as db:

    row = db.execute("""
        SELECT payload, last_seen
        FROM nodes
        WHERE id = ?
        AND revoked = 0
    """, (WORKER,)).fetchone()

    assert row, "Target Worker not found"

    node = json.loads(row[0])

    assert time.time() - row[1] <= 20, (
        "Worker offline"
    )

    active = db.execute("""
        SELECT COUNT(*)
        FROM jobs
        WHERE status IN (
            'queued', 'dispatched', 'running'
        )
        AND (
            worker_id = ?
            OR target_node_id = ?
        )
    """, (WORKER, WORKER)).fetchone()[0]

    assert active == 0, "Worker already has an active job"

caps = node.get("capabilities") or {}

compute = node.get("compute") or {}

network = node.get("network") or {}

vulkan = compute.get("vulkan") or {}

assert node["version"] == "0.5.13-dev"

assert caps.get("runtime_provision")

assert caps.get("native_vulkan_probe")

assert caps.get("multi_runtime_registry")

assert network.get("connected")

assert vulkan.get("initialized")

assert compute.get("runtime_ready")

assert compute.get("runtime_id") == (
    "llama-b12674-cuda12.4-win-amd64"
)

print("WORKER:", node["hostname"])
print("VERSION:", node["version"])
print("ACTIVE CUDA:", compute["runtime_id"])
print("VULKAN INITIALIZED:", vulkan["initialized"])
print("REQUESTED RUNTIME:", RUNTIME)
print("CATALOG SEQUENCE:", SEQUENCE)

payload = json.dumps({
    "worker_id": WORKER,
    "runtime_id": RUNTIME,
    "catalog_sequence": SEQUENCE,
}).encode()

request = urllib.request.Request(
    MASTER + "/api/v1/admin/jobs/runtime",
    data=payload,
    headers={
        "Authorization": "Bearer " + token,
        "Content-Type": "application/json",
    },
    method="POST",
)

try:

    with urllib.request.urlopen(
        request, timeout=15
    ) as response:

        job = json.load(response)

except urllib.error.HTTPError as error:

    print("HTTP:", error.code)
    print(error.read(4096).decode())
    raise SystemExit(1)

print(json.dumps(job, indent=2))

print("===== VULKAN PROVISIONING JOB SUBMITTED =====")
