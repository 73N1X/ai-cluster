import sqlite3
import json
import time

with sqlite3.connect(
    "file:data/cluster-test.db?mode=ro",
    uri=True,
) as db:

    rows = db.execute("""
        SELECT payload, last_seen
        FROM nodes
        WHERE revoked = 0
    """).fetchall()

print("AI CLUSTER - RUNTIME RECOVERY")
print("=" * 75)

for payload, last_seen in rows:

    node = json.loads(payload)
    compute = node.get("compute") or {}

    print("WORKER:", node["hostname"])
    print("VERSION:", node["version"])
    print("ONLINE:", time.time() - last_seen <= 20)
    print("RECOVERY PENDING:", compute.get("runtime_recovery_pending", False))
    print("ACTIVE RUNTIME:", compute.get("runtime_id"))
    print("ACTIVE READY:", compute.get("runtime_ready"))

    for runtime in compute.get("runtimes") or []:

        print(
            "RUNTIME:",
            runtime["id"],
            "| READY:", runtime["ready"],
        )

    print("-" * 75)
