#!/usr/bin/env python3

import json
import urllib.request

from pathlib import Path
from datetime import datetime, timezone

token = next(
    line.split("=", 1)[1].strip()
    for line in Path(
        "/opt/ai-cluster/config/master-test.env"
    ).read_text().splitlines()
    if line.startswith("CLUSTER_TOKEN=")
)

request = urllib.request.Request(
    "http://127.0.0.1:8091/api/v1/nodes",
    headers={
        "Authorization": "Bearer " + token,
    },
)

with urllib.request.urlopen(
    request, timeout=5,
) as response:
    nodes = json.load(response)

now = datetime.now(timezone.utc)

print("AI CLUSTER — DEVELOPMENT")
print(now.strftime("%Y-%m-%d %H:%M:%S UTC"))
print("=" * 75)

for node in sorted(
    nodes,
    key=lambda n: n["hostname"],
):

    last = datetime.fromisoformat(
        node["last_seen"].replace("Z", "+00:00")
    )

    online = (now-last).total_seconds() <= 20

    compute = node.get("compute") or {}
    capabilities = node.get("capabilities") or {}
    network = node.get("network") or {}

    print("NODE:", node["hostname"])
    print("STATUS:", "ONLINE" if online else "OFFLINE")
    print("VERSION:", node["version"])

    if online:
        print(
            "PRIVATE NETWORK:",
            network.get("connected", False),
        )

        print(
            "CUDA API:",
            compute.get("cuda_driver_api", "N/A"),
        )

        print(
            "RUNTIME PROVISION:",
            capabilities.get("runtime_provision", False),
        )

        print(
            "MODEL PROVISION:",
            capabilities.get("model_provision", False),
        )

        print(
            "RUNTIME READY:",
            compute.get("runtime_ready", False),
        )

        print(
            "RUNTIME ID:",
            compute.get("runtime_id", "NONE"),
        )

        print(
            "VERIFIED MODELS:",
            len(compute.get("models") or []),
        )

        for model in compute.get("models") or []:
            print(
                "  MODEL:",
                model["model_id"],
                "| VERIFIED:",
                model["verified"],
            )

    print("-" * 75)
