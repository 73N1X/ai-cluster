#!/usr/bin/env python3

import sqlite3
import json
import time

from datetime import datetime, timezone

MIB = 1024 * 1024
NOW = datetime.now(timezone.utc)

def age(value):
    if not value:
        return "N/A"

    try:
        timestamp = datetime.fromisoformat(
            value.replace("Z", "+00:00")
        )

        return f"{max(0, (NOW - timestamp).total_seconds()):.1f}s"

    except (ValueError, TypeError):
        return "INVALID"

with sqlite3.connect(
    "file:data/cluster-test.db?mode=ro",
    uri=True
) as db:

    print("AI CLUSTER - PERSISTENT ENGINE MONITOR")
    print("=" * 78)

    total = 0

    for payload, last_seen in db.execute("""
        SELECT payload, last_seen
        FROM nodes
        WHERE revoked = 0
        ORDER BY last_seen DESC
    """):

        node = json.loads(payload)
        compute = node.get("compute") or {}
        online = time.time() - last_seen <= 20

        print()
        print("WORKER:", node.get("hostname"))
        print("STATUS:", "ONLINE" if online else "OFFLINE")
        print("VERSION:", node.get("version"))

        if not online:
            print("ENGINE: UNAVAILABLE")
            continue

        engines = compute.get("engines") or []

        if not engines:
            print("ENGINE: COLD / NOT LOADED")

        for engine in engines:
            total += 1

            print("-" * 78)
            print("STATE:", engine.get("state", "").upper())
            print("BACKEND:", engine.get("backend"))
            print("PID:", engine.get("pid"))
            print("GPU:", engine.get("gpu_uuid"))
            print("MODEL:", engine.get("model_id"))
            print("RUNTIME:", engine.get("runtime_id"))
            print("CONTEXT:", engine.get("context_tokens"))
            print("ENGINE AGE:", age(engine.get("created_at")))
            print("LAST USED:", age(engine.get("last_used_at")))
            print("STATE AGE:", age(engine.get("updated_at")))
            print("REQUESTS:", engine.get("completed_requests", 0))
            print("REUSED:", engine.get("reused_requests", 0))

            total_buffers = 0

            for label, key in (
                ("MODEL BUFFER", "model_buffer_bytes"),
                ("KV BUFFER", "kv_buffer_bytes"),
                ("COMPUTE BUFFER", "compute_buffer_bytes"),
            ):
                value = engine.get(key, 0)
                total_buffers += value

                print(f"{label}: {value / MIB:.2f} MiB")

            print(f"REPORTED BUFFERS: {total_buffers / MIB:.2f} MiB")

        for gpu in node.get("gpus") or []:
            print(
                "GPU MEMORY:",
                gpu.get("name"),
                gpu.get("vram_free_mb"),
                "/",
                gpu.get("vram_total_mb"),
                "MiB free",
            )

    print()
    print("=" * 78)
    print("REPORTED ENGINES ON ONLINE WORKERS:", total)
