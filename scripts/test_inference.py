#!/usr/bin/env python3

import json
import sqlite3
import time
import urllib.request
import urllib.error

from pathlib import Path
from concurrent.futures import ThreadPoolExecutor

BASE = Path("/opt/ai-cluster")

MASTER = "http://127.0.0.1:8091"

MODEL = "qwen2.5-coder-7b-instruct-q4_k_m"

config = {}

for line in (BASE / "config/master-test.env").read_text().splitlines():
    if "=" in line and not line.startswith("#"):
        key, value = line.split("=", 1)
        config[key] = value.strip().strip('"')

token = config["CLUSTER_TOKEN"]

request = {
    "prompt": (
        "Write a thread-safe counter in Go using sync.Mutex. "
        "Include Increment and Value methods. "
        "Return only Go code."
    ),
    "context_tokens": 1024,
    "max_tokens": 512,
    "temperature": 0.0,
}

workers = []

with sqlite3.connect(
    f"file:{BASE}/data/cluster-test.db?mode=ro",
    uri=True,
) as db:

    for payload, last_seen in db.execute("""
        SELECT payload, last_seen
        FROM nodes
        WHERE revoked = 0
    """):
        node = json.loads(payload)

        caps = node.get("capabilities") or {}
        compute = node.get("compute") or {}
        network = node.get("network") or {}

        if time.time() - last_seen > 20:
            continue

        if not caps.get("inference_execution"):
            continue

        if not network.get("connected"):
            continue

        if not compute.get("runtime_ready"):
            continue

        models = compute.get("models") or []

        if not any(
            m.get("model_id") == MODEL
            and m.get("installed")
            and m.get("verified")
            for m in models
        ):
            continue

        workers.append(node)

def submit(node):
    payload = json.dumps({
        "worker_id": node["id"],
        "model_id": MODEL,
        "inference": request,
    }).encode()

    req = urllib.request.Request(
        MASTER + "/api/v1/admin/jobs/inference",
        data=payload,
        headers={
            "Authorization": "Bearer " + token,
            "Content-Type": "application/json",
        },
        method="POST",
    )

    try:
        with urllib.request.urlopen(req, timeout=15) as response:
            job = json.load(response)

        return {
            "worker": node["hostname"],
            "status": "QUEUED",
            "job_id": job["id"],
        }

    except urllib.error.HTTPError as exc:
        return {
            "worker": node["hostname"],
            "status": "REJECTED",
            "http": exc.code,
            "error": exc.read(4096).decode(errors="replace"),
        }

    except Exception as exc:
        return {
            "worker": node["hostname"],
            "status": "ERROR",
            "error": str(exc),
        }

print("AI CLUSTER - FIRST REAL INFERENCE")
print("=" * 65)

print("Eligible workers:", len(workers))
print("Model:", MODEL)
print("Context:", request["context_tokens"])
print("Max tokens:", request["max_tokens"])
print("Temperature:", request["temperature"])
print("Prompt:", request["prompt"])

assert workers, "No eligible inference workers"

print()

for worker in workers:
    print("READY:", worker["hostname"])

print()

with ThreadPoolExecutor(max_workers=len(workers)) as executor:
    results = list(executor.map(submit, workers))

for result in results:
    print(json.dumps(result, indent=2))

assert all(
    result["status"] == "QUEUED"
    for result in results
), "One or more inference requests failed"

print()
print("ALL INFERENCE JOBS SUBMITTED")
