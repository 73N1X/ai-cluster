#!/usr/bin/env python3

import json
import urllib.request
import urllib.error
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

WORKER = namespace["WORKER"]
MODEL = namespace["MODEL"]
GPU = namespace["GPU"]

MASTER = namespace["MASTER"]
TOKEN = namespace["TOKEN"]

with connect() as db:

    row = db.execute("""
        SELECT payload FROM nodes
        WHERE id = ? AND revoked = 0
    """, (WORKER,)).fetchone()

    assert row, "Worker unavailable"

    node = json.loads(row["payload"])

    assert node["version"] == "0.5.18-dev"

    active = db.execute("""
        SELECT COUNT(*) FROM jobs
        WHERE status IN ('queued', 'dispatched', 'running')
    """).fetchone()[0]

    assert active == 0, "Active jobs detected"

    profiles = db.execute("""
        SELECT backend FROM performance_profiles_v2
        WHERE worker_id = ?
        AND gpu_uuid = ?
        AND model_id = ?
        AND context_tokens = 1024
    """, (
        WORKER,
        GPU.lower(),
        MODEL,
    )).fetchall()

    assert {"CUDA", "Vulkan"}.issubset(
        {row[0] for row in profiles}
    ), "Missing performance profiles"

print("===== AUTOMATIC INFERENCE TEST =====", flush=True)

print("Checking cold engine state", flush=True)
wait_engine(WORKER, timeout=100)

def submit_auto(context_tokens=1024, expected=201):

    payload = {
        "worker_id": "auto",
        "model_id": MODEL,
        "inference": {
            "prompt": (
                "Write a Go function that adds two integers. "
                "Return only code."
            ),
            "context_tokens": context_tokens,
            "max_tokens": 128,
            "temperature": 0.0,
        },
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
            request, timeout=15,
        ) as response:

            status = response.status
            output = json.load(response)

    except urllib.error.HTTPError as error:

        status = error.code
        output = error.read().decode()

    assert status == expected, (
        f"Expected HTTP {expected}, received {status}: {output}"
    )

    if expected != 201:
        return None

    assert output["worker_id"] == WORKER

    job_id = output["id"]

    with connect() as db:

        row = db.execute("""
            SELECT inference_request
            FROM jobs
            WHERE id = ?
        """, (job_id,)).fetchone()

        assert row

        assignment = json.loads(row[0])

    assert assignment["gpu_uuid"].lower() == GPU.lower()

    backend = assignment.get("backend") or "CUDA"

    print(json.dumps({
        "job": job_id,
        "worker": output["worker_id"],
        "selected_backend": backend,
        "gpu_uuid": assignment["gpu_uuid"],
        "context": context_tokens,
    }), flush=True)

    return job_id, backend


results = []
previous_pid = None

for index in range(2):

    job_id, backend = submit_auto()

    # Validate the backend selected by the Master.
    assert backend == "CUDA", (
        f"Unexpected scheduler selection: {backend}"
    )

    result = wait_result(job_id)

    engine = wait_engine(
        WORKER,
        completed=index + 1,
        timeout=20,
    )

    reused = bool(result.get("engine_reused"))

    assert result.get("backend", "CUDA") == backend
    assert result["gpu_uuid"].lower() == GPU.lower()
    assert reused == (index == 1)

    if index == 1:

        assert engine["pid"] == previous_pid
        assert result["startup_ms"] == 0

    else:

        assert result["startup_ms"] > 0

    previous_pid = engine["pid"]

    entry = {
        "mode": "WARM" if reused else "COLD",
        "backend": backend,
        "runtime": result["runtime_id"],
        "pid": engine["pid"],
        "startup_ms": result["startup_ms"],
        "duration_ms": result["duration_ms"],
        "prompt_speed": result["prompt_tokens_per_second"],
        "generation_speed": result["tokens_per_second"],
        "engine_reused": reused,
    }

    results.append(entry)

    print(json.dumps(entry, indent=2), flush=True)

print("===== AUTOMATIC INFERENCE RESULTS =====")

print(json.dumps(results, indent=2))

print("===== AUTOMATIC INFERENCE TEST PASS =====")
