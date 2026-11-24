import json
import secrets
import urllib.request
import urllib.error

BASE = "http://127.0.0.1:8091"

with open("config/master-test.env") as f:
    cfg = dict(
        line.strip().split("=", 1)
        for line in f
        if "=" in line and not line.startswith("#")
    )

admin = cfg["CLUSTER_TOKEN"]

def post(path, token=None, data=None):
    headers = {"Content-Type": "application/json"}

    if token:
        headers["Authorization"] = "Bearer " + token

    req = urllib.request.Request(
        BASE + path,
        data=json.dumps(data or {}).encode(),
        headers=headers,
        method="POST"
    )

    try:
        with urllib.request.urlopen(req, timeout=15) as r:
            return r.status, json.load(r)
    except urllib.error.HTTPError as e:
        return e.code, json.load(e)

def check(name, actual, expected):
    if actual != expected:
        raise SystemExit(
            f"FAIL: {name}: HTTP {actual}, expected {expected}"
        )
    print(f"PASS: {name} (HTTP {actual})")

endpoint = "/api/v1/nodes/network/provision"

node_id = secrets.token_hex(16)

node = {
    "id": node_id,
    "hostname": "network-test-worker",
    "os": "windows",
    "arch": "amd64",
    "version": "0.4.0-dev",
    "address": "",
    "gpus": [],
    "available": False
}

enrolled = False

try:
    status, _ = post(endpoint)
    check("Missing credential", status, 401)

    status, _ = post(endpoint, admin)
    check("Admin credential rejected", status, 401)

    status, result = post("/api/v1/admin/invitations", admin)
    check("Create invitation", status, 201)

    status, result = post(
        "/api/v1/nodes/enroll",
        result["invitation"],
        node
    )
    check("Enroll test worker", status, 201)

    enrolled = True
    token = result["worker_token"]

    status, result = post(endpoint, token)
    check("Automatic network provisioning", status, 200)

    assert result["auth_key"].startswith("tskey-auth-")
    print("PASS: Valid network auth key received")
    print("PASS: Authentication key not displayed")

    del result

    status, _ = post(endpoint, token)
    check("Provisioning rate limit", status, 429)

    status, _ = post(
        "/api/v1/admin/nodes/revoke",
        admin,
        {"node_id": node_id}
    )
    check("Revoke test worker", status, 200)
    enrolled = False

    status, _ = post(endpoint, token)
    check("Revoked worker rejected", status, 401)

    print("\nALL NETWORK API TESTS PASSED")

finally:
    if enrolled:
        post(
            "/api/v1/admin/nodes/revoke",
            admin,
            {"node_id": node_id}
        )
