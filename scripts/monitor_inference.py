#!/usr/bin/env python3

import sqlite3
import json

from datetime import datetime, timezone

db = sqlite3.connect(
    "file:/opt/ai-cluster/data/cluster-test.db?mode=ro",
    uri=True,
    timeout=5,
)

print("AI CLUSTER - INFERENCE MONITOR")
print(datetime.now(timezone.utc).isoformat())
print("=" * 75)

nodes = db.execute("""
    SELECT payload, last_seen
    FROM nodes
    WHERE revoked = 0
    ORDER BY last_seen DESC
""").fetchall()

now = int(datetime.now(timezone.utc).timestamp())

for payload, last_seen in nodes:
    node = json.loads(payload)

    caps = node.get("capabilities") or {}
    compute = node.get("compute") or {}

    online = now - last_seen <= 20

    print("WORKER:", node.get("hostname"))
    print("STATUS:", "ONLINE" if online else "OFFLINE")
    print("VERSION:", node.get("version"))
    print("INFERENCE:", caps.get("inference_execution", False))
    print("RUNTIME READY:", compute.get("runtime_ready", False))
    print("VERIFIED MODELS:", len(compute.get("models") or []))

    for gpu in node.get("gpus") or []:
        print(
            "GPU:", gpu.get("name"),
            "| FREE:", gpu.get("vram_free_mb"),
            "/", gpu.get("vram_total_mb"), "MiB"
        )

    print("-" * 75)

print()
print("INFERENCE JOBS")
print("=" * 75)

jobs = db.execute("""
    SELECT
        n.payload,
        j.id,
        j.status,
        j.model_id,
        j.created_at,
        j.finished_at,
        j.result
    FROM jobs j
    JOIN nodes n ON n.id = j.worker_id
    WHERE j.type = 'inference'
    ORDER BY j.created_at DESC
    LIMIT 6
""").fetchall()

if not jobs:
    print("No inference jobs assigned")

for payload, job_id, status, model_id, created, finished, result in jobs:

    node = json.loads(payload)

    print("WORKER:", node.get("hostname"))
    print("JOB:", job_id)
    print("MODEL:", model_id)
    print("STATUS:", status.upper())
    print("ELAPSED:", max(0, (finished or now) - created), "s")

    if result:
        data = json.loads(result)

        if data.get("error"):
            print("ERROR:", data["error"])

        output = data.get("inference")

        if output:
            print("RUNTIME:", output.get("runtime_id"))
            print("CONTEXT:", output.get("context_tokens"))
            print("PROMPT TOKENS:", output.get("prompt_tokens"))
            print("GENERATED TOKENS:", output.get("generated_tokens"))
            print("STARTUP:", output.get("startup_ms"), "ms")
            print("GENERATION:", output.get("generation_ms"), "ms")
            print("TOTAL:", output.get("duration_ms"), "ms")
            print("PROMPT SPEED:", output.get("prompt_tokens_per_second"), "t/s")
            print("GENERATION SPEED:", output.get("tokens_per_second"), "t/s")
            print("FINISH:", output.get("finish_reason"))
            print()
            print("GENERATED RESPONSE:")
            print(output.get("text"))

    print("-" * 75)

db.close()
