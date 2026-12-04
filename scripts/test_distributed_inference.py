#!/usr/bin/env python3

import json
import sqlite3
import time
import urllib.request
import urllib.error
from pathlib import Path

source = Path("scripts/test_persistent_vulkan.py").read_text()
namespace = {}

exec(source.split("\nworkers = []", 1)[0], namespace)

MASTER = namespace["MASTER"].rstrip("/")
TOKEN = namespace["TOKEN"]

db = sqlite3.connect("data/cluster-test.db")
db.row_factory = sqlite3.Row

active = db.execute("""
    SELECT COUNT(*) FROM jobs
    WHERE status IN ('queued','dispatched','running')
""").fetchone()[0]

assert active == 0, "Active jobs detected"

payload = {
    "coordinator_id": "7b2ae7c5d973c07c112c7dcfaa6b73e4",
    "participant_id": "d0c94b2bef3598bd74ab1288d0f08a98",
    "coordinator_gpu_uuid": "GPU-4f64c3ea-97c4-e5a0-b97b-9c83026de4e5",
    "participant_gpu_uuid": "GPU-95541b22-41e6-6c9b-51c8-f97f3cdb4b26",
    "runtime_id": "llama-b12674-cuda13.5-win-amd64",
    "model_id": "qwen2.5-coder-7b-instruct-q4_k_m",
    "inference": {
        "prompt": "Write a Go function that adds two integers. Return only code.",
        "context_tokens": 1024,
        "max_tokens": 64,
        "temperature": 0.1
    }
}

request = urllib.request.Request(
    MASTER + "/api/v1/admin/jobs/distributed-inference",
    data=json.dumps(payload).encode(),
    headers={
        "Authorization": "Bearer " + TOKEN,
        "Content-Type": "application/json"
    },
    method="POST"
)

try:
    with urllib.request.urlopen(request, timeout=30) as response:
        result = json.load(response)
        print("HTTP:", response.status)
except urllib.error.HTTPError as error:
    print("HTTP:", error.code)
    print(error.read().decode())
    raise SystemExit(1)

job_id = result["id"]
Path("/tmp/ai-cluster-distributed-job.id").write_text(job_id)

print("Job:", job_id)

while True:
    row = db.execute("""
        SELECT j.status, j.result, j.created_at,
               j.expires_at, s.participant_state,
               s.stop_requested
        FROM jobs j
        JOIN distributed_inference_sessions s ON s.job_id = j.id
        WHERE j.id = ?
    """, (job_id,)).fetchone()

    if row is None:
        raise SystemExit("Job not found")

    print(
        time.strftime("%H:%M:%S"),
        "| Job:", row["status"],
        "| Participant:", row["participant_state"],
        "| Stop:", row["stop_requested"],
        "| Elapsed:", int(time.time() - row["created_at"]), "s"
    )

    if row["status"] in ("completed", "failed", "expired"):
        print("\n===== FINAL RESULT =====")
        print(json.dumps(json.loads(row["result"] or "{}"), indent=2))
        break

    if time.time() > row["expires_at"] + 10:
        raise SystemExit("Session deadline exceeded")

    time.sleep(5)

print("Active jobs:", db.execute("""
    SELECT COUNT(*) FROM jobs
    WHERE status IN ('queued','dispatched','running')
""").fetchone()[0])

db.close()
