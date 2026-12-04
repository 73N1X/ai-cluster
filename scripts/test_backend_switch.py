#!/usr/bin/env python3

import json
from pathlib import Path

source = Path("scripts/test_persistent_vulkan.py").read_text()
namespace = {}

exec(
    source.split("\nworkers = []", 1)[0],
    namespace,
)

connect = namespace["connect"]
wait_result = namespace["wait_result"]
wait_engine = namespace["wait_engine"]
submit = namespace["submit"]

WORKER = namespace["WORKER"]
VULKAN = namespace["RUNTIME"]
CUDA = "llama-b12674-cuda12.4-win-amd64"

with connect() as db:
    row = db.execute("""
        SELECT payload
        FROM nodes
        WHERE id = ? AND revoked = 0
    """, (WORKER,)).fetchone()

    assert row, "Worker unavailable"
    node = json.loads(row["payload"])

assert node["version"] == "0.5.13-dev"

wait_engine(WORKER)

sequence = [
    ("CUDA", False),
    ("Vulkan", False),
    ("Vulkan", True),
    ("CUDA", False),
    ("CUDA", True),
]

prompt = (
    "Write a Go function that adds two integers. "
    "Return only code."
)

previous_pid = None
completed = 0
results = []

for backend, reused in sequence:

    runtime = VULKAN if backend == "Vulkan" else CUDA

    # Explicit Vulkan assignment.
    # CUDA retains the established legacy assignment route.
    import urllib.request

    inference = {
        "prompt": prompt,
        "context_tokens": 1024,
        "max_tokens": 128,
        "temperature": 0.0,
    }

    if backend == "Vulkan":
        inference.update({
            "backend": "Vulkan",
            "runtime_id": VULKAN,
            "gpu_uuid": namespace["GPU"],
        })

    payload = {
        "worker_id": WORKER,
        "model_id": namespace["MODEL"],
        "inference": inference,
    }

    request = urllib.request.Request(
        namespace["MASTER"] + "/api/v1/admin/jobs/inference",
        data=json.dumps(payload).encode(),
        headers={
            "Authorization": "Bearer " + namespace["TOKEN"],
            "Content-Type": "application/json",
        },
        method="POST",
    )

    with urllib.request.urlopen(request, timeout=15) as response:
        job_id = json.load(response)["id"]

    result = wait_result(job_id)

    completed = completed + 1 if reused else 1

    engine = wait_engine(
        WORKER,
        completed=completed,
        timeout=20,
    )

    assert result["runtime_id"] == runtime
    assert result.get("backend", "CUDA") == backend
    assert engine["backend"] == backend
    assert engine["runtime_id"] == runtime

    assert result["gpu_uuid"].lower() == namespace["GPU"].lower()
    assert engine["gpu_uuid"].lower() == namespace["GPU"].lower()

    assert bool(result.get("engine_reused")) == reused

    pid = engine["pid"]

    if reused:
        assert pid == previous_pid
        assert result["startup_ms"] == 0
    else:
        assert pid != previous_pid
        assert result["startup_ms"] > 0

    previous_pid = pid

    entry = {
        "backend": backend,
        "mode": "WARM" if reused else "COLD",
        "pid": pid,
        "startup_ms": result["startup_ms"],
        "duration_ms": result["duration_ms"],
        "prompt_speed": result["prompt_tokens_per_second"],
        "generation_speed": result["tokens_per_second"],
    }

    results.append(entry)

    print(json.dumps(entry), flush=True)

print("Checking final automatic release", flush=True)

wait_engine(WORKER, timeout=100)

print(json.dumps(results, indent=2))
print("===== BACKEND SWITCH TEST PASS =====")
