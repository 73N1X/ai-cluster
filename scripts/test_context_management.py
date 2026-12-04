#!/usr/bin/env python3

import json
import sqlite3
import time
import urllib.request
import urllib.error

from pathlib import Path

BASE = "http://127.0.0.1:8091/v1"

KEY = Path("config/openai-test.key").read_text().strip()

MODEL = "qwen3-4b-instruct-2507-q4_k_m"

DATABASE = "file:data/cluster-test.db?mode=ro"

CONTEXT = 32768

MAX_TOKENS = 128


def connect():
    db = sqlite3.connect(
        DATABASE,
        uri=True,
        timeout=5,
    )

    db.row_factory = sqlite3.Row

    return db


def payload(content, stream=False):

    result = {
        "model": MODEL,
        "messages": [
            {
                "role": "user",
                "content": content,
            }
        ],
        "temperature": 0,
        "max_tokens": MAX_TOKENS,
        "stream": stream,
    }

    if stream:
        result["stream_options"] = {
            "include_usage": True,
        }

    return result


def request(body):

    req = urllib.request.Request(
        BASE + "/chat/completions",
        data=json.dumps(body).encode(),
        headers={
            "Authorization": "Bearer " + KEY,
            "Content-Type": "application/json",
            "Accept": (
                "text/event-stream"
                if body.get("stream")
                else "application/json"
            ),
        },
        method="POST",
    )

    return urllib.request.urlopen(
        req,
        timeout=750,
    )


def complete(content):

    try:

        with request(payload(content)) as response:
            result = json.load(response)

    except urllib.error.HTTPError as error:

        print("HTTP STATUS:", error.code)
        print("HTTP BODY:", error.read(8192).decode(
            "utf-8", errors="replace"
        ))

        raise

    assert result["object"] == "chat.completion"

    job_id = result["id"].removeprefix("chatcmpl-")

    with connect() as db:

        row = db.execute("""
            SELECT worker_id, status, result
            FROM jobs
            WHERE id = ?
        """, (job_id,)).fetchone()

    assert row
    assert row["status"] == "completed"

    inference = json.loads(row["result"])["inference"]

    assert inference["context_tokens"] == CONTEXT

    print("Worker:", row["worker_id"])
    print("Context:", inference["context_tokens"])
    print("Prompt tokens:", inference["prompt_tokens"])
    print("Generated tokens:", inference["generated_tokens"])
    print("Engine reused:", inference.get("engine_reused", False))
    print("Startup:", inference.get("startup_ms"), "ms")

    return row["worker_id"], inference


def wait_engine(worker_id, completed):

    deadline = time.monotonic() + 20

    while time.monotonic() < deadline:

        with connect() as db:

            row = db.execute("""
                SELECT payload, last_seen
                FROM nodes
                WHERE id = ? AND revoked = 0
            """, (worker_id,)).fetchone()

        assert row, "Worker unavailable"

        assert time.time() - row["last_seen"] <= 20

        node = json.loads(row["payload"])

        engines = (
            (node.get("compute") or {}).get("engines")
            or []
        )

        for engine in engines:

            if (
                engine.get("state") == "idle"
                and engine.get("context_tokens") == CONTEXT
                and engine.get("completed_requests", 0) >= completed
            ):

                print("Engine PID:", engine["pid"])

                return engine

        time.sleep(0.5)

    raise RuntimeError("Expected resident engine not observed")


def verify_error(error):

    assert error["code"] == "context_length_exceeded", error

    assert error["type"] == "invalid_request_error", error

    print("Error code:", error["code"])
    print("Error type:", error["type"])
    print("Error message:", error["message"])


# Select the same context tier for valid and oversized requests.
# Repeated synthetic words are not private user data.

VALID = (
    " hello" * 11000
    + "\nIgnore the repeated words. Reply only with OK."
)

OVERSIZED = (
    " x" * 34000
    + "\nReply only with OK."
)


with connect() as db:

    active = db.execute("""
        SELECT COUNT(*) FROM jobs
        WHERE status IN ('queued', 'dispatched', 'running')
    """).fetchone()[0]

    assert active == 0, "Other jobs active; test aborted"


print("\n===== TEST 1: VALID LARGE CONTEXT =====")

worker_id, first = complete(VALID)

engine = wait_engine(worker_id, completed=1)

pid = engine["pid"]

completed = engine["completed_requests"]

print("Initial PID:", pid)

print("VALID CONTEXT PASS")


print("\n===== TEST 2: NON-STREAM CONTEXT OVERFLOW =====")

try:

    with request(payload(OVERSIZED)) as response:
        raise AssertionError(
            "Oversized request unexpectedly accepted"
        )

except urllib.error.HTTPError as error:

    assert error.code == 400, error.code

    verify_error(json.load(error)["error"])


print("HTTP 400 CONTEXT ERROR PASS")


print("\n===== TEST 3: STREAM CONTEXT OVERFLOW =====")

stream_error = None
rejected_job = None

try:

    with request(payload(OVERSIZED, stream=True)) as response:

        for raw in response:

            line = raw.decode().strip()

            if not line.startswith("data:"):
                continue

            data = line[5:].strip()

            if data == "[DONE]":
                break

            event = json.loads(data)

            if event.get("id"):
                rejected_job = event["id"].removeprefix(
                    "chatcmpl-"
                )

            if "error" in event:
                stream_error = event["error"]
                break

            for choice in event.get("choices", []):

                delta = choice.get("delta", {})

                assert not delta.get("content")
                assert not delta.get("tool_calls")

except urllib.error.HTTPError as error:

    assert error.code == 400

    stream_error = json.load(error)["error"]


assert stream_error, "Missing structured SSE error"

verify_error(stream_error)

if rejected_job:

    with connect() as db:

        row = db.execute("""
            SELECT worker_id, status, result
            FROM jobs WHERE id = ?
        """, (rejected_job,)).fetchone()

    assert row
    assert row["worker_id"] == worker_id
    assert row["status"] == "failed"

    assert json.loads(row["result"])["error"] == (
        "context_length_exceeded"
    )

print("SSE CONTEXT ERROR PASS")


print("\n===== TEST 4: ENGINE PRESERVATION =====")

after_rejection = wait_engine(
    worker_id,
    completed=completed,
)

assert after_rejection["pid"] == pid, (
    "Engine PID changed after rejection"
)

assert after_rejection["completed_requests"] == completed

print("Original PID:", pid)
print("Current PID:", after_rejection["pid"])

print("ENGINE PRESERVATION PASS")


print("\n===== TEST 5: RECOVERY INFERENCE =====")

next_worker, second = complete(VALID)

assert next_worker == worker_id, "Scheduler changed worker"

assert second.get("engine_reused"), "Expected warm inference"

assert second.get("startup_ms") == 0

final_engine = wait_engine(
    worker_id,
    completed=completed + 1,
)

assert final_engine["pid"] == pid

print("RECOVERY INFERENCE PASS")

print("\n===== CONTEXT MANAGEMENT PHYSICAL TEST PASS =====")
