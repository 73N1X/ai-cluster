#!/usr/bin/env python3

import json
import urllib.request
import urllib.error
import time
from pathlib import Path

source = Path(
    "scripts/test_automatic_inference.py"
).read_text()

namespace = {}

exec(
    source.split("\nresults = []", 1)[0],
    namespace,
)

connect = namespace["connect"]
wait_result = namespace["wait_result"]
wait_engine = namespace["wait_engine"]
submit_auto = namespace["submit_auto"]

WORKER = namespace["WORKER"]
MODEL = namespace["MODEL"]
GPU = namespace["GPU"]
MASTER = namespace["MASTER"]
TOKEN = namespace["TOKEN"]

RESOURCE = "pci/0000:01:00.0"
VULKAN = "llama-b12674-vulkan-win-amd64"


def submit_manual(backend, expected=201):

    inference = {
        "prompt": (
            "Explain how a hash table works in "
            "at least 300 words, with examples."
        ),
        "context_tokens": 1024,
        "max_tokens": 512,
        "temperature": 0.0,
        "gpu_uuid": GPU,
    }

    if backend == "Vulkan":

        inference["backend"] = "Vulkan"
        inference["runtime_id"] = VULKAN

    payload = {
        "worker_id": WORKER,
        "model_id": MODEL,
        "inference": inference,
    }

    request = urllib.request.Request(
        MASTER + "/api/v1/admin/jobs/inference",
        data=json.dumps(payload).encode(),
        headers={
            "Authorization": "Bearer " + TOKEN,
            "Content-Type": "application/json",
        },
        method="POST",
    )

    try:

        with urllib.request.urlopen(
            request, timeout=15
        ) as response:

            status = response.status
            output = json.load(response)

    except urllib.error.HTTPError as error:

        status = error.code
        output = error.read().decode()

    assert status == expected, (
        f"Expected HTTP {expected}, got {status}: {output}"
    )

    if expected != 201:

        print(
            f"[OK] {backend} rejected: HTTP {status}",
            flush=True,
        )

        return None

    assert output.get("gpu_resource_id") == RESOURCE, output

    print(json.dumps({
        "job": output["id"],
        "backend": backend,
        "resource": output["gpu_resource_id"],
    }), flush=True)

    return output["id"]


def verify_reservation(job_id):

    with connect() as db:

        row = db.execute("""
            SELECT gpu_resource_id, status
            FROM jobs
            WHERE id = ?
        """, (job_id,)).fetchone()

    assert row
    assert row[0] == RESOURCE, tuple(row)

    print("[OK] Physical reservation:", row[0], flush=True)


def wait_running(job_id):

    deadline = time.monotonic() + 60

    while time.monotonic() < deadline:

        with connect() as db:

            row = db.execute("""
                SELECT status FROM jobs
                WHERE id = ?
            """, (job_id,)).fetchone()

        assert row

        if row[0] == "running":
            return

        assert row[0] in (
            "queued", "dispatched"
        ), f"Unexpected state: {row[0]}"

        time.sleep(0.2)

    raise AssertionError("Running transition timeout")


print("===== CUDA PHYSICAL RESERVATION =====", flush=True)

first = submit_manual("CUDA")

verify_reservation(first)

wait_running(first)

print("===== CROSS-BACKEND EXCLUSION =====", flush=True)

submit_manual("Vulkan", expected=409)

submit_manual("CUDA", expected=409)

submit_auto(expected=409)

result = wait_result(first)

assert result.get("backend", "CUDA") == "CUDA"

engine = wait_engine(
    WORKER, completed=1, timeout=20
)

cuda_pid = engine["pid"]

print("CUDA PID:", cuda_pid, flush=True)

print("===== CUDA SCOPED ENGINE REUSE =====", flush=True)

second = submit_manual("CUDA")

result = wait_result(second)

assert result.get("engine_reused")
assert result["startup_ms"] == 0

engine = wait_engine(
    WORKER, completed=2, timeout=20
)

assert engine["pid"] == cuda_pid

print("[OK] CUDA scoped engine reused", flush=True)

print("===== VULKAN RESOURCE REASSIGNMENT =====", flush=True)

third = submit_manual("Vulkan")

verify_reservation(third)

result = wait_result(third)

assert result["backend"] == "Vulkan"
assert not result.get("engine_reused")

engine = wait_engine(
    WORKER, completed=1, timeout=20
)

assert engine["backend"] == "Vulkan"

vulkan_pid = engine["pid"]

assert vulkan_pid != cuda_pid

print("Vulkan PID:", vulkan_pid, flush=True)

print("===== VULKAN SCOPED ENGINE REUSE =====", flush=True)

fourth = submit_manual("Vulkan")

result = wait_result(fourth)

assert result.get("engine_reused")
assert result["startup_ms"] == 0

engine = wait_engine(
    WORKER, completed=2, timeout=20
)

assert engine["pid"] == vulkan_pid

print("[OK] Vulkan scoped engine reused", flush=True)

print("===== AUTOMATIC SCOPED ASSIGNMENT =====", flush=True)

job_id, backend = submit_auto()

verify_reservation(job_id)

result = wait_result(job_id)

assert result.get("backend", "CUDA") == backend

print("===== AUTOMATIC ENGINE RELEASE =====", flush=True)

wait_engine(WORKER, timeout=100)

print("===== GPU RESERVATION TEST PASS =====", flush=True)
