#!/usr/bin/env python3

import json
import os
import time
import urllib.request

from pathlib import Path


BASE = os.environ.get(
    "AI_CLUSTER_OPENAI_BASE_URL",
    "http://127.0.0.1:8091/v1",
).rstrip("/")

KEY = os.environ.get("AI_CLUSTER_OPENAI_API_KEY")

if not KEY:
    KEY = Path("config/openai-test.key").read_text().strip()

assert KEY, "Missing OpenAI API key"


def request(path, payload=None):

    headers = {
        "Authorization": f"Bearer {KEY}",
        "Content-Type": "application/json",
        "User-Agent": "AICluster-Integration-Test/1.0",
    }

    body = None

    if payload is not None:
        body = json.dumps(payload).encode("utf-8")

        if payload.get("stream"):
            headers["Accept"] = "text/event-stream"

    req = urllib.request.Request(
        BASE + path,
        data=body,
        headers=headers,
    )

    return urllib.request.urlopen(req, timeout=800)


def complete(payload):

    with request("/chat/completions", payload) as response:
        return json.load(response)


with request("/models") as response:
    models = json.load(response)["data"]

model = os.environ.get("AI_CLUSTER_TEST_MODEL")

if not model:
    model = next(
        (
            item["id"]
            for item in models
            if "qwen" in item["id"].lower()
            and "coder" in item["id"].lower()
        ),
        None,
    )

assert model, "Test model unavailable"

assert model in {
    item["id"] for item in models
}, "Requested model not authorized by catalog"

tool_choice = os.environ.get(
    "AI_CLUSTER_TEST_TOOL_CHOICE",
    "required",
)

assert tool_choice in ("auto", "required")

print("Tool choice:", tool_choice)

print("Model:", model)


tools = [
    {
        "type": "function",
        "function": {
            "name": "get_weather",
            "description": "Return the current weather for a city.",
            "parameters": {
                "type": "object",
                "properties": {
                    "city": {
                        "type": "string",
                    }
                },
                "required": ["city"],
                "additionalProperties": False,
            },
        },
    }
]

messages = [
    {
        "role": "system",
        "content": (
            "You are a helpful assistant. "
            "Use the provided tools when requested. "
            "Never invent tool results."
        ),
    },
    {
        "role": "user",
        "content": (
            "Call get_weather for Santo Domingo."
        ),
    },
]

base_payload = {
    "model": model,
    "messages": messages,
    "tools": tools,
    "tool_choice": tool_choice,
    "parallel_tool_calls": False,
    "temperature": 0.0,
    "max_tokens": 512,
}


def validate_call(call):

    assert call["id"], "Missing call ID"

    assert call["type"] == "function"

    function = call["function"]

    assert function["name"] == "get_weather"

    arguments = json.loads(function["arguments"])

    assert isinstance(arguments, dict)

    assert "santo domingo" in arguments["city"].lower()

    print("Tool:", function["name"])
    print("Arguments:", arguments)


print("\n===== CONVENTIONAL TOOL CALL =====")

started = time.monotonic()

result = complete({
    **base_payload,
    "stream": False,
})

choice = result["choices"][0]

assert choice["finish_reason"] == "tool_calls"

assistant = choice["message"]

assert assistant["role"] == "assistant"
assert len(assistant["tool_calls"]) == 1

call = assistant["tool_calls"][0]

validate_call(call)

print("Usage:", result["usage"])
print("Elapsed:", round(time.monotonic() - started, 3), "s")
print("CONVENTIONAL TOOL CALL PASS")


print("\n===== STREAMING TOOL CALL =====")

started = time.monotonic()

first_tool_delta = None
calls = {}
finish = None
usage = None
done = False
fragments = 0
text = []

with request(
    "/chat/completions",
    {
        **base_payload,
        "stream": True,
        "stream_options": {
            "include_usage": True,
        },
    },
) as response:

    for raw in response:

        line = raw.decode("utf-8").strip()

        if not line.startswith("data:"):
            continue

        data = line[5:].strip()

        if data == "[DONE]":
            done = True
            break

        event = json.loads(data)

        if "error" in event:
            raise RuntimeError(event["error"])

        if event.get("usage"):
            usage = event["usage"]

        for choice in event.get("choices", []):

            delta = choice.get("delta", {})

            if delta.get("content"):
                text.append(delta["content"])

            for fragment in delta.get("tool_calls", []):

                fragments += 1

                if first_tool_delta is None:
                    first_tool_delta = time.monotonic()

                index = fragment["index"]

                call = calls.setdefault(
                    index,
                    {
                        "id": "",
                        "type": "",
                        "function": {
                            "name": "",
                            "arguments": "",
                        },
                    },
                )

                if fragment.get("id"):
                    call["id"] += fragment["id"]

                if fragment.get("type"):
                    call["type"] = fragment["type"]

                function = fragment.get("function", {})

                call["function"]["name"] += function.get(
                    "name", "",
                )

                call["function"]["arguments"] += function.get(
                    "arguments", "",
                )

            if choice.get("finish_reason"):
                finish = choice["finish_reason"]


assert done, "Missing SSE DONE"
assert finish == "tool_calls", finish
assert len(calls) == 1, calls
assert first_tool_delta is not None
assert usage is not None

call = calls[0]

validate_call(call)

print("Tool fragments:", fragments)
print("Usage:", usage)

print(
    "Time to first tool delta:",
    round(first_tool_delta - started, 3),
    "s",
)

print("Elapsed:", round(time.monotonic() - started, 3), "s")
print("STREAMING TOOL CALL PASS")


print("\n===== TOOL RESULT FOLLOW-UP =====")

history = messages + [
    {
        "role": "assistant",
        "content": "".join(text) or None,
        "tool_calls": [call],
    },
    {
        "role": "tool",
        "tool_call_id": call["id"],
        "content": json.dumps({
            "city": "Santo Domingo",
            "temperature_celsius": 29,
            "condition": "sunny",
        }),
    },
]

result = complete({
    "model": model,
    "messages": history,
    "tools": tools,
    "tool_choice": "none",
    "temperature": 0.0,
    "max_tokens": 256,
    "stream": False,
})

choice = result["choices"][0]

assert choice["finish_reason"] == "stop"

answer = choice["message"]["content"]

assert answer
assert "29" in answer
assert not choice["message"].get("tool_calls")

print("Assistant:", answer)
print("Usage:", result["usage"])
print("TOOL RESULT FOLLOW-UP PASS")

print("\n===== PHYSICAL OPENAI TOOL CALLING PASS =====")
