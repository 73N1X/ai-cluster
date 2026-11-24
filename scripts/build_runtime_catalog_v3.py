#!/usr/bin/env python3

import base64
import json
import os
import subprocess
import tempfile

from pathlib import Path
from datetime import datetime, timezone

os.umask(0o077)

ROOT = Path(__file__).resolve().parent.parent

STAGING = ROOT / "data/runtime-staging"

SOURCE = STAGING / "catalog-v2.signed.json"

DESTINATION = STAGING / "catalog-v3.signed.json"

PRIVATE_KEY = ROOT / "config/signing/update-private.pem"
PUBLIC_KEY = ROOT / "worker/update-public.pem"

VULKAN = Path(
    "/tmp/ai-cluster-vulkan/distribution.json"
)

assert not DESTINATION.exists()

old = json.loads(SOURCE.read_bytes())

old_payload = base64.b64decode(
    old["payload"], validate=True
)

old_signature = base64.b64decode(
    old["signature"], validate=True
)

def verify(payload, signature):

    with tempfile.TemporaryDirectory() as directory:

        directory = Path(directory)

        message = directory / "payload.bin"
        signed = directory / "signature.bin"

        message.write_bytes(payload)
        signed.write_bytes(signature)

        subprocess.run([
            "openssl", "pkeyutl",
            "-verify", "-rawin", "-pubin",
            "-inkey", str(PUBLIC_KEY),
            "-in", str(message),
            "-sigfile", str(signed),
        ], check=True)

verify(old_payload, old_signature)

catalog = json.loads(old_payload)

assert catalog["schema"] == 1
assert catalog["channel"] == "dev"
assert catalog["kind"] == "runtime_catalog"
assert catalog["sequence"] == 2
assert len(catalog["runtimes"]) == 2

distribution = json.loads(VULKAN.read_bytes())

assert distribution["id"] == \
    "llama-b12674-vulkan-win-amd64"

assert distribution["backend"] == "Vulkan"

assert distribution["download_bytes"] == 39041988
assert distribution["installed_bytes"] == 111040797

catalog["sequence"] = 3

catalog["published_at"] = datetime.now(
    timezone.utc
).isoformat()

catalog["runtimes"].append(distribution)

payload = json.dumps(
    catalog,
    sort_keys=True,
    separators=(",", ":"),
).encode()

with tempfile.TemporaryDirectory() as directory:

    directory = Path(directory)

    message = directory / "payload.bin"
    signature = directory / "signature.bin"

    message.write_bytes(payload)

    subprocess.run([
        "openssl", "pkeyutl",
        "-sign", "-rawin",
        "-inkey", str(PRIVATE_KEY),
        "-in", str(message),
        "-out", str(signature),
    ], check=True)

    signature_bytes = signature.read_bytes()

verify(payload, signature_bytes)

envelope = {
    "payload": base64.b64encode(payload).decode(),
    "signature": base64.b64encode(signature_bytes).decode(),
}

with DESTINATION.open("x") as output:
    json.dump(envelope, output, indent=2)
    output.flush()
    os.fsync(output.fileno())

print("=" * 70)
print("CATALOG SEQUENCE:", catalog["sequence"])

for item in catalog["runtimes"]:
    print("-" * 70)
    print("RUNTIME:", item["id"])
    print("BACKEND:", item["backend"])
    print("DOWNLOAD:", item["download_bytes"])
    print("INSTALLED:", item["installed_bytes"])

print("=" * 70)
print("SIGNATURE VERIFIED")
print("CATALOG:", DESTINATION)
print("LOCAL TEST CATALOG ONLY")
print("NOT PUBLISHED")
