#!/usr/bin/env python3

import sqlite3
import json
import time

with sqlite3.connect(
    "file:data/cluster-test.db?mode=ro",
    uri=True,
) as db:

    print("AI CLUSTER - MODEL RECOVERY")
    print("=" * 75)

    for payload, last_seen in db.execute("""
        SELECT payload, last_seen
        FROM nodes
        WHERE revoked = 0
        ORDER BY last_seen DESC
    """):

        node = json.loads(payload)
        compute = node.get("compute") or {}
        capabilities = node.get("capabilities") or {}
        models = compute.get("models") or []

        print("WORKER:", node.get("hostname"))
        print("VERSION:", node.get("version"))
        print("ONLINE:", time.time() - last_seen <= 20)

        print(
            "MULTIBACKEND PERFORMANCE:",
            capabilities.get("multi_backend_performance", False),
        )

        print(
            "RUNTIME RECOVERY PENDING:",
            compute.get("runtime_recovery_pending", False),
        )

        print(
            "MODEL RECOVERY PENDING:",
            compute.get(
                "model_recovery_pending",
                False if capabilities.get(
                    "multi_backend_performance"
                ) else "UNKNOWN - LEGACY WORKER",
            ),
        )

        print("VERIFIED MODELS:", len(models))

        for model in models:
            print(
                "MODEL:", model.get("model_id"),
                "| VERIFIED:", model.get("verified"),
                "| SEQUENCE:", model.get("catalog_sequence"),
            )

        print("-" * 75)
