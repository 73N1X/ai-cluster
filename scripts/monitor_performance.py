#!/usr/bin/env python3

import sqlite3
import json
import time

MIB = 1024 * 1024
NOW = int(time.time())

def memory(value):
    if value is None:
        return "N/A"
    return f"{value / MIB:.2f} MiB"

with sqlite3.connect(
    "file:data/cluster-test.db?mode=ro",
    uri=True,
) as db:

    db.row_factory = sqlite3.Row

    print("AI CLUSTER - PERFORMANCE REGISTRY")
    print("=" * 78)

    exists = db.execute("""
        SELECT 1 FROM sqlite_master
        WHERE type = 'table'
        AND name = 'performance_profiles'
    """).fetchone()

    if not exists:
        print("Performance Registry has not been deployed yet.")
        raise SystemExit(0)

    nodes = db.execute("""
        SELECT id, payload, last_seen
        FROM nodes
        WHERE revoked = 0
        ORDER BY last_seen DESC
    """).fetchall()

    for node in nodes:
        payload = json.loads(node["payload"])
        online = NOW - node["last_seen"] <= 20
        hostname = payload.get("hostname", node["id"])
        compute = payload.get("compute") or {}

        print()
        print("WORKER:", hostname)
        print("STATUS:", "ONLINE" if online else "OFFLINE")
        print("VERSION:", payload.get("version"))
        print("RUNTIME:", compute.get("runtime_id", "N/A"))

        profiles = db.execute("""
            SELECT *
            FROM performance_profiles
            WHERE worker_id = ?
            ORDER BY gpu_uuid, measured_at DESC
        """, (node["id"],)).fetchall()

        if not profiles:
            print("PERFORMANCE PROFILE: NOT MEASURED")

        for p in profiles:
            age = max(0, NOW - p["measured_at"])

            current = (
                age < 86400
                and p["runtime_id"] == compute.get("runtime_id")
                and p["cuda_driver_api"] ==
                    compute.get("cuda_driver_api")
            )

            print("-" * 78)
            print("GPU UUID:", p["gpu_uuid"])
            print("MODEL:", p["model_id"])
            print("PROFILE:", p["benchmark_profile"])
            print("PROFILE AGE:", age, "s")
            print("PROFILE STATUS:",
                  "CURRENT" if current else "STALE")
            print("CONTEXT:", p["context_tokens"])
            print("PROMPT TOKENS:", p["prompt_tokens"])
            print("GENERATED TOKENS:", p["generated_tokens"])
            print("PROMPT SPEED:",
                  round(p["prompt_tokens_per_second"], 2), "t/s")
            print("GENERATION SPEED:",
                  round(p["tokens_per_second"], 2), "t/s")
            print("STARTUP:", p["startup_ms"], "ms")
            print("TOTAL:", p["duration_ms"], "ms")
            print("VRAM TOTAL:",
                  memory(p["vram_total_bytes"]))
            print("VRAM FREE BEFORE:",
                  memory(p["vram_free_before_bytes"]))
            print("MODEL BUFFER:",
                  memory(p["cuda_model_buffer_bytes"]))
            print("KV BUFFER:",
                  memory(p["cuda_kv_buffer_bytes"]))
            print("COMPUTE BUFFER:",
                  memory(p["cuda_compute_buffer_bytes"]))

            buffers = [
                p["cuda_model_buffer_bytes"],
                p["cuda_kv_buffer_bytes"],
                p["cuda_compute_buffer_bytes"],
            ]

            print("REPORTED CUDA BUFFERS:",
                  memory(sum(v for v in buffers if v is not None)))

            if any(v is None for v in buffers):
                print("NOTE: Buffer measurements are incomplete.")

    print()
    print("=" * 78)
    print("ACTIVE PERFORMANCE BENCHMARKS")

    jobs = db.execute("""
        SELECT j.id, j.status, j.inference_request,
               n.payload
        FROM jobs j
        JOIN nodes n ON n.id = j.worker_id
        WHERE j.type = 'inference'
        AND j.status IN ('queued', 'dispatched', 'running')
    """).fetchall()

    count = 0

    for job in jobs:
        request = json.loads(job["inference_request"] or "{}")

        if not request.get("benchmark_profile"):
            continue

        count += 1

        node = json.loads(job["payload"])

        print(
            node.get("hostname"),
            request.get("benchmark_profile"),
            job["status"].upper(),
        )

    print("TOTAL:", count)
