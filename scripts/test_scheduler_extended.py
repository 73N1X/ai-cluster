#!/usr/bin/env python3

import json
import urllib.request
from pathlib import Path

source = Path(
    "scripts/test_automatic_inference.py"
).read_text()

namespace = {}

exec(
    source.split("\nresults = []", 1)[0],
    namespace,
)

connect = namespace["connect"]
wait_result = namespace["wait_result"]
wait_engine = namespace["wait_engine"]
submit_auto = namespace["submit_auto"]

WORKER = namespace["WORKER"]
MODEL = namespace["MODEL"]
GPU = namespace["GPU"]
MASTER = namespace["MASTER"]
TOKEN = namespace["TOKEN"]

VULKAN = "llama-b12674-vulkan-win-amd64"

print("===== UNMEASURED CONTEXT FALLBACK =====", flush=True)

wait_engine(WORKER, timeout=100)

job_id, backend = submit_auto(context_tokens=2048)

result = wait_result(job_id)

assert result["context_tokens"] == 2048
assert result.get("backend", "CUDA") == backend
assert result["gpu_uuid"].lower() == GPU.lower()

print(json.dumps({
    "job": job_id,
    "backend": backend,
    "context": result["context_tokens"],
    "duration_ms": result["duration_ms"],
    "generated_tokens": result["generated_tokens"],
}, indent=2), flush=True)

print("===== CONTEXT FALLBACK PASS =====", flush=True)

print("===== PREPARE RESIDENT VULKAN ENGINE =====", flush=True)

payload = {
    "worker_id": WORKER,
    "model_id": MODEL,
    "inference": {
        "prompt": "Write a Go function that adds two integers.",
        "context_tokens": 1024,
        "max_tokens": 128,
        "temperature": 0.0,
        "backend": "Vulkan",
        "runtime_id": VULKAN,
        "gpu_uuid": GPU,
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

with urllib.request.urlopen(request, timeout=15) as response:
    job_id = json.load(response)["id"]

result = wait_result(job_id)

assert result["backend"] == "Vulkan"

engine = wait_engine(
    WORKER,
    completed=1,
    timeout=20,
)

assert engine["backend"] == "Vulkan"

previous_pid = engine["pid"]

print("RESIDENT VULKAN PID:", previous_pid, flush=True)

print("===== AUTOMATIC RESIDENT BACKEND EVALUATION =====", flush=True)

job_id, backend = submit_auto(context_tokens=1024)

result = wait_result(job_id)

assert result.get("backend", "CUDA") == backend

reused = bool(result.get("engine_reused"))

engine = wait_engine(
    WORKER,
    completed=2 if reused else 1,
    timeout=20,
)

if backend == "Vulkan" and reused:
    assert engine["pid"] == previous_pid
    assert result["startup_ms"] == 0

print(json.dumps({
    "job": job_id,
    "selected_backend": backend,
    "previous_vulkan_pid": previous_pid,
    "current_pid": engine["pid"],
    "engine_reused": reused,
    "startup_ms": result["startup_ms"],
    "duration_ms": result["duration_ms"],
    "prompt_tokens": result["prompt_tokens"],
    "generated_tokens": result["generated_tokens"],
}, indent=2), flush=True)

print("===== EXTENDED SCHEDULER TEST PASS =====")
