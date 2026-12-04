import json
import time
import urllib.request
import urllib.error

from pathlib import Path

BASE = "http://127.0.0.1:8091/v1"

KEY = Path(
    "config/openai-test.key"
).read_text().strip()

MODEL = "qwen2.5-coder-7b-instruct-q4_k_m"

def request(payload):
    req = urllib.request.Request(
        BASE + "/chat/completions",
        data=json.dumps(payload).encode(),
        headers={
            "Authorization": "Bearer " + KEY,
            "Content-Type": "application/json",
            "Accept": (
                "text/event-stream"
                if payload.get("stream")
                else "application/json"
            ),
        },
        method="POST",
    )

    try:
        return urllib.request.urlopen(
            req, timeout=750,
        )

    except urllib.error.HTTPError as error:
        print("HTTP ERROR:", error.code)
        print(error.read().decode())
        raise SystemExit(1)


# ==========================================================
# TEST 1: STANDARD CHAT COMPLETION
# ==========================================================

print("===== STANDARD CHAT COMPLETION =====")

payload = {
    "model": MODEL,
    "messages": [
        {
            "role": "system",
            "content": "You are an expert Go programmer."
        },
        {
            "role": "user",
            "content": (
                "Write a Go function named Add "
                "that adds two integers. Output only code."
            )
        }
    ],
    "temperature": 0,
    "max_tokens": 128,
    "stream": False,
}

started = time.monotonic()

with request(payload) as response:
    result = json.load(response)

elapsed = time.monotonic() - started

assert result["object"] == "chat.completion"
assert result["model"] == MODEL

choice = result["choices"][0]

assert choice["message"]["role"] == "assistant"
assert choice["message"]["content"].strip()
assert choice["finish_reason"] in ("stop", "length")

usage = result["usage"]

assert usage["prompt_tokens"] > 0
assert usage["completion_tokens"] > 0
assert usage["total_tokens"] == (
    usage["prompt_tokens"] + usage["completion_tokens"]
)

print(json.dumps(result, indent=2))
print(f"Total latency: {elapsed:.3f}s")
print("===== STANDARD COMPLETION PASS =====")


# ==========================================================
# TEST 2: REAL SSE STREAMING
# ==========================================================

print("\n===== NATIVE SSE STREAMING =====")

payload["stream"] = True

payload["stream_options"] = {
    "include_usage": True
}

payload["max_tokens"] = 256

payload["messages"][-1]["content"] = (
    "Explain Go goroutines in five concise paragraphs "
    "and include one short code example."
)

started = time.monotonic()

first_token = None
last_token = None
chunks = 0
usage = None
finish_reason = None
done = False
content = []
stream_id = None

with request(payload) as response:

    assert response.headers.get(
        "Content-Type", ""
    ).startswith("text/event-stream")

    for raw in response:

        line = raw.decode().strip()

        if not line.startswith("data:"):
            continue

        data = line[5:].strip()

        if data == "[DONE]":
            done = True
            break

        event = json.loads(data)

        if "error" in event:
            print("\nSTREAM ERROR:", event["error"])
            raise SystemExit(1)

        assert event["object"] == "chat.completion.chunk"
        assert event["model"] == MODEL

        if stream_id is None:
            stream_id = event["id"]

        assert stream_id == event["id"]

        if event.get("usage"):
            usage = event["usage"]

        for choice in event.get("choices", []):

            delta = choice.get("delta", {})
            text = delta.get("content", "")

            if text:
                now = time.monotonic()

                if first_token is None:
                    first_token = now

                last_token = now

                chunks += 1
                content.append(text)

                print(text, end="", flush=True)

            if choice.get("finish_reason"):
                finish_reason = choice["finish_reason"]

elapsed = time.monotonic() - started

print("\n\n===== STREAM METRICS =====")

assert done, "Missing DONE marker"
assert chunks > 1, "No progressive delivery observed"
assert first_token is not None
assert usage is not None
assert finish_reason in ("stop", "length")
assert "".join(content).strip()

assert usage["total_tokens"] == (
    usage["prompt_tokens"] + usage["completion_tokens"]
)

print("Time to first token:", round(first_token-started, 3), "s")
print("Total latency:", round(elapsed, 3), "s")
print("Content delivery span:", round(last_token-first_token, 3), "s")
print("Content chunks:", chunks)
print("Output bytes:", len("".join(content).encode()))
print("Finish reason:", finish_reason)
print("Usage:", json.dumps(usage))
print("DONE marker:", done)

print("\n===== SSE STREAMING PASS =====")
print("===== OPENAI API PHYSICAL VALIDATION PASS =====")
