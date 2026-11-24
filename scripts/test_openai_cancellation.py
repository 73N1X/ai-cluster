import json
import time
import sqlite3
import urllib.request

from pathlib import Path

BASE = "http://127.0.0.1:8091/v1"
KEY = Path("config/openai-test.key").read_text().strip()
MODEL = "qwen2.5-coder-7b-instruct-q4_k_m"

db = sqlite3.connect(
    "file:data/cluster-test.db?mode=ro",
    uri=True,
)

print("===== PREVIOUS PHYSICAL INFERENCE RESULTS =====")

for row in db.execute("""
    SELECT id, worker_id, status, result
    FROM jobs
    WHERE type = 'inference'
    AND status = 'completed'
    ORDER BY created_at DESC
    LIMIT 2
"""):
    job_id, worker, status, result = row

    print("Job:", job_id)
    print("Worker:", worker)
    print("Status:", status)
    print(json.dumps(json.loads(result), indent=2))
    print()

active = db.execute("""
    SELECT COUNT(*) FROM jobs
    WHERE status IN ('queued', 'dispatched', 'running')
""").fetchone()[0]

assert active == 0, "Existing active jobs detected"

print("===== PHYSICAL STREAM CANCELLATION =====")

payload = {
    "model": MODEL,
    "messages": [
        {
            "role": "user",
            "content": (
                "Write a comprehensive programming tutorial "
                "covering 100 examples of Go concurrency. "
                "Explain every example in detail."
            )
        }
    ],
    "max_tokens": 512,
    "temperature": 0.7,
    "stream": True
}

request = urllib.request.Request(
    BASE + "/chat/completions",
    data=json.dumps(payload).encode(),
    headers={
        "Authorization": "Bearer " + KEY,
        "Content-Type": "application/json",
        "Accept": "text/event-stream",
    },
    method="POST",
)

job_id = None
chunks = 0

with urllib.request.urlopen(request, timeout=750) as response:

    for raw in response:
        line = raw.decode().strip()

        if not line.startswith("data:"):
            continue

        data = line[5:].strip()

        if data == "[DONE]":
            raise RuntimeError("Generation finished before cancellation")

        event = json.loads(data)

        if "error" in event:
            raise RuntimeError(event["error"])

        job_id = event["id"].removeprefix("chatcmpl-")

        for choice in event.get("choices", []):
            text = choice.get("delta", {}).get("content")

            if text:
                chunks += 1
                print(text, end="", flush=True)

        if chunks >= 10:
            break

assert job_id
assert chunks >= 10

disconnected = time.monotonic()

print("\n\n===== CLIENT DISCONNECTED =====")
print("Job:", job_id)
print("Received chunks:", chunks)

deadline = disconnected + 60

while time.monotonic() < deadline:

    row = db.execute("""
        SELECT status, cancel_requested, result
        FROM jobs
        WHERE id = ?
    """, (job_id,)).fetchone()

    assert row is not None

    status, cancelled, result = row

    print(
        f"Status={status} | "
        f"CancelRequested={cancelled}"
    )

    if status in ("completed", "failed", "expired"):
        break

    time.sleep(1)

assert cancelled == 1, "Cancellation was not persisted"
assert status == "failed", f"Unexpected terminal state: {status}"

print("Cancellation latency:",
      round(time.monotonic()-disconnected, 3), "s")

if result:
    print(json.dumps(json.loads(result), indent=2))

active = db.execute("""
    SELECT COUNT(*) FROM jobs
    WHERE id = ?
    AND status IN ('queued', 'dispatched', 'running')
""", (job_id,)).fetchone()[0]

assert active == 0

print("Active target jobs:", active)
print("===== PHYSICAL CANCELLATION PASS =====")

db.close()
