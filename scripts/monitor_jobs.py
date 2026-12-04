#!/usr/bin/env python3

import sqlite3
import json

from datetime import datetime, timezone

db = sqlite3.connect(
    "file:/opt/ai-cluster/data/cluster-test.db?mode=ro",
    uri=True,
    timeout=5,
)

now = datetime.now(timezone.utc)

rows = db.execute("""
    SELECT
        n.payload,
        j.type,
        j.status,
        j.runtime_id,
        j.model_id,
        j.catalog_sequence,
        j.created_at,
        j.finished_at,
        j.result
    FROM jobs j
    JOIN nodes n ON n.id = j.worker_id
    ORDER BY j.created_at DESC
    LIMIT 12
""").fetchall()

print("PROVISIONING JOBS")
print("=" * 75)

for row in rows:
    (
        node, kind, status,
        runtime_id, model_id,
        sequence, created,
        finished, result,
    ) = row

    hostname = json.loads(node)["hostname"]

    end = finished or int(now.timestamp())
    elapsed = max(0, end-created)

    hours, remainder = divmod(elapsed, 3600)
    minutes, seconds = divmod(remainder, 60)

    print("WORKER:", hostname)
    print("JOB:", kind)
    print("STATUS:", status.upper())
    print("ARTIFACT:", runtime_id or model_id or "N/A")
    print("CATALOG:", sequence)
    print(
        "ELAPSED:",
        f"{hours:02d}:{minutes:02d}:{seconds:02d}",
    )

    if result:
        try:
            data = json.loads(result)

            if data.get("error"):
                print("ERROR:", data["error"])

            if data.get("runtime"):
                runtime = data["runtime"]

                print("READY:", runtime.get("ready"))

                for device in runtime.get("devices") or []:
                    print("DEVICE:", device)

            if data.get("model"):
                model = data["model"]

                print("VERIFIED:", model.get("verified"))
                print("FILES:", model.get("files_verified"))
                print("BYTES:", model.get("total_bytes"))

        except (ValueError, TypeError):
            print("RESULT:", result)

    print("-" * 75)

db.close()
