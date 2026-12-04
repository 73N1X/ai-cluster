#!/usr/bin/env python3

import sqlite3
import json
import time
from datetime import datetime, timezone

DB = "/opt/ai-cluster/data/cluster-test.db"
MIB = 1024 * 1024

db = sqlite3.connect(
    f"file:{DB}?mode=ro",
    uri=True,
    timeout=5,
)

db.row_factory = sqlite3.Row

print("AI CLUSTER - MULTIBACKEND PERFORMANCE")
print(datetime.now(timezone.utc).isoformat())
print("=" * 78)

exists = db.execute("""
    SELECT 1 FROM sqlite_master
    WHERE type = 'table'
    AND name = 'performance_profiles_v2'
""").fetchone()

if not exists:
    print("Performance V2 storage not initialized")
    db.close()
    raise SystemExit(0)

rows = db.execute("""
    SELECT p.*, n.payload, n.last_seen
    FROM performance_profiles_v2 p
    JOIN nodes n ON n.id = p.worker_id
    WHERE n.revoked = 0
    ORDER BY p.worker_id, p.gpu_uuid, p.backend,
             p.measured_at DESC
""").fetchall()

for row in rows:

    node = json.loads(row["payload"])
    age = time.time() - row["measured_at"]

    fresh = 0 <= age < 86400

    allocated = sum(
        row[key] or 0
        for key in [
            "model_buffer_bytes",
            "kv_buffer_bytes",
            "compute_buffer_bytes",
        ]
    )

    print("WORKER:", node["hostname"])
    print("ONLINE:", time.time() - row["last_seen"] <= 20)
    print("BACKEND:", row["backend"])
    print("GPU UUID:", row["gpu_uuid"])
    print("RUNTIME:", row["runtime_id"])
    print("DRIVER API:", row["driver_api"])

    if row["backend"] == "Vulkan":
        print("DRIVER UUID:", row["driver_uuid"])
        print("DRIVER VERSION:", row["driver_version"])

    print("MODEL:", row["model_id"])
    print("PROFILE:", row["benchmark_profile"])
    print("CONTEXT:", row["context_tokens"])
    print("PROMPT TOKENS:", row["prompt_tokens"])
    print("GENERATED TOKENS:", row["generated_tokens"])

    print(
        "PROMPT SPEED:",
        f"{row['prompt_tokens_per_second']:.2f} t/s",
    )

    print(
        "GENERATION SPEED:",
        f"{row['tokens_per_second']:.2f} t/s",
    )

    print("STARTUP:", row["startup_ms"], "ms")
    print("DURATION:", row["duration_ms"], "ms")
    print("ALLOCATED:", f"{allocated / MIB:.2f} MiB")
    print("AGE:", f"{age / 3600:.2f} hours")
    print("TTL FRESH:", fresh)

    print("-" * 78)

print("TOTAL PROFILES:", len(rows))

db.close()
