#!/usr/bin/env python3

import json
import sqlite3
import time
import urllib.request

from pathlib import Path
from concurrent.futures import ThreadPoolExecutor

BASE = Path("/opt/ai-cluster")
MASTER = "http://127.0.0.1:8091"
MODEL = "qwen2.5-coder-7b-instruct-q4_k_m"

RUNTIME = "llama-b12674-vulkan-win-amd64"
WORKER = "d0c94b2bef3598bd74ab1288d0f08a98"
GPU = "GPU-95541b22-41e6-6c9b-51c8-f97f3cdb4b26"

config = {}

for line in (BASE / "config/master-test.env").read_text().splitlines():
    if "=" in line and not line.startswith("#"):
        key, value = line.split("=", 1)
        config[key] = value.strip().strip('"')

TOKEN = config["CLUSTER_TOKEN"]

def connect():
    db = sqlite3.connect(
        f"file:{BASE}/data/cluster-test.db?mode=ro",
        uri=True,
        timeout=5,
    )

    db.row_factory = sqlite3.Row
    return db

def submit(node, prompt):

    payload = json.dumps({
        "worker_id": node["id"],
        "model_id": MODEL,
        "inference": {
            "backend": "Vulkan",
            "runtime_id": RUNTIME,
            "gpu_uuid": GPU,
            "prompt": prompt,
            "context_tokens": 1024,
            "max_tokens": 128,
            "temperature": 0.0,
        },
    }).encode()

    request = urllib.request.Request(
        MASTER + "/api/v1/admin/jobs/inference",
        data=payload,
        headers={
            "Authorization": "Bearer " + TOKEN,
            "Content-Type": "application/json",
        },
        method="POST",
    )

    with urllib.request.urlopen(
        request, timeout=15
    ) as response:

        return json.load(response)["id"]

def wait_result(job_id):

    deadline = time.monotonic() + 720

    while time.monotonic() < deadline:

        with connect() as db:
            row = db.execute("""
                SELECT status, result
                FROM jobs
                WHERE id = ?
            """, (job_id,)).fetchone()

        if row is None:
            raise RuntimeError("Job disappeared")

        if row["status"] == "completed":
            result = json.loads(row["result"])
            return result["inference"]

        if row["status"] in ("failed", "expired"):
            raise RuntimeError(
                f"Job {row['status']}: {row['result']}"
            )

        time.sleep(0.5)

    raise TimeoutError("Inference job timed out")

def wait_engine(node_id, completed=None, timeout=90):

    deadline = time.monotonic() + timeout

    while time.monotonic() < deadline:

        with connect() as db:
            row = db.execute("""
                SELECT payload, last_seen
                FROM nodes
                WHERE id = ? AND revoked = 0
            """, (node_id,)).fetchone()

        if row is None or time.time() - row["last_seen"] > 20:
            raise RuntimeError("Worker disconnected")

        node = json.loads(row["payload"])
        engines = (node.get("compute") or {}).get("engines") or []

        if completed is None and not engines:
            return None

        for engine in engines:
            if (
                completed is not None
                and engine.get("state") == "idle"
                and engine.get("completed_requests") == completed
            ):
                return engine

        time.sleep(0.5)

    raise TimeoutError("Expected engine state not observed")

PROMPTS = [
    "Write a Go function that adds two integers. Return only code.",
    "Write a Go function that reverses a string. Return only code.",
    "Write a Go function that calculates a factorial. Return only code.",
]

def test_worker(node):

    name = node["hostname"]

    wait_engine(node["id"])

    results = []
    pid = None

    for i, prompt in enumerate(PROMPTS):

        job_id = submit(node, prompt)
        result = wait_result(job_id)

        assert result.get("backend") == "Vulkan"
        assert result["runtime_id"] == RUNTIME
        assert result["gpu_uuid"].lower() == GPU.lower()

        engine = wait_engine(
            node["id"],
            completed=i + 1,
            timeout=20,
        )

        if i == 0:
            assert not result.get("engine_reused", False)
            assert result["startup_ms"] > 0
            pid = engine["pid"]

        else:
            assert result.get("engine_reused"), "Expected warm inference"
            assert result["startup_ms"] == 0
            assert engine["pid"] == pid, "Engine PID changed"

        assert engine["reused_requests"] == i
        assert engine["pid"] > 0
        assert engine["backend"] == "Vulkan"
        assert engine["runtime_id"] == RUNTIME
        assert engine["gpu_uuid"].lower() == GPU.lower()

        results.append({
            "request": i + 1,
            "mode": "WARM" if i else "COLD",
            "pid": engine["pid"],
            "startup_ms": result["startup_ms"],
            "duration_ms": result["duration_ms"],
            "engine_age_ms": result.get("engine_age_ms"),
            "tokens": result["generated_tokens"],
            "tokens_per_second": result["tokens_per_second"],
            "prompt_tokens": result["prompt_tokens"],
            "prompt_tokens_per_second": result["prompt_tokens_per_second"],
            "generation_ms": result["generation_ms"],
            "backend": result["backend"],
            "model_buffer_bytes": result["vulkan_model_buffer_bytes"],
            "kv_buffer_bytes": result["vulkan_kv_buffer_bytes"],
            "compute_buffer_bytes": result["vulkan_compute_buffer_bytes"],
        })

        print(
            f"{name} | Request {i+1} | "
            f"{results[-1]['mode']} | "
            f"PID={engine['pid']} | "
            f"startup={result['startup_ms']}ms",
            flush=True,
        )

    print(
        f"{name} | Checking automatic engine release",
        flush=True,
    )

    wait_engine(node["id"], timeout=100)

    return {
        "worker": name,
        "results": results,
        "same_pid": True,
        "automatic_release": True,
        "status": "PASS",
    }

workers = []

with connect() as db:

    for row in db.execute("""
        SELECT payload, last_seen
        FROM nodes
        WHERE revoked = 0
    """):

        node = json.loads(row["payload"])
        compute = node.get("compute") or {}
        caps = node.get("capabilities") or {}
        network = node.get("network") or {}

        if time.time() - row["last_seen"] > 20:
            continue

        if node.get("version") != "0.5.18-dev":
            continue

        if not caps.get("inference_execution"):
            continue

        if not caps.get("gpu_selection"):
            continue

        if not network.get("connected"):
            continue

        if node["id"] != WORKER:
            continue

        if compute.get("runtime_recovery_pending"):
            continue

        if not caps.get("multi_backend_inference"):
            continue

        if not any(
            r.get("id") == RUNTIME
            and r.get("backend") == "Vulkan"
            and r.get("ready")
            for r in compute.get("runtimes") or []
        ):
            continue

        if not any(
            m.get("model_id") == MODEL
            and m.get("installed")
            and m.get("verified")
            for m in compute.get("models") or []
        ):
            continue

        active = db.execute("""
            SELECT COUNT(*) FROM jobs
            WHERE worker_id = ?
            AND status IN ('queued', 'dispatched', 'running')
        """, (node["id"],)).fetchone()[0]

        if active:
            continue

        workers.append(node)

assert workers, "No eligible idle v0.5.18-dev workers"

print("AI CLUSTER - PERSISTENT VULKAN INFERENCE TEST")
print("Eligible workers:", len(workers))

with ThreadPoolExecutor(max_workers=len(workers)) as executor:
    results = list(executor.map(test_worker, workers))

print(json.dumps(results, indent=2))
print("ALL PERSISTENT VULKAN INFERENCE TESTS PASSED")
