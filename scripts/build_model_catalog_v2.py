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
STAGING = ROOT / "data/model-staging"

PRIVATE_KEY = ROOT / "config/signing/update-private.pem"
PUBLIC_KEY = ROOT / "worker/update-public.pem"

DOMAIN = b"AICluster/ModelCatalog/v1\x00"

CURRENT = ROOT / "releases/models/dev/catalog.json"
DESTINATION = STAGING / "catalog-v2.signed.json"

REPOSITORY = "bartowski/Qwen_Qwen3-4B-Instruct-2507-GGUF"
REVISION = "ae44f08e1392f39c0e474af10c3ff8355c8b6688"
FILENAME = "Qwen_Qwen3-4B-Instruct-2507-Q4_K_M.gguf"
SHA256 = "2fde00ce69dd4899c70d020845e2638353015bba0fdf161b3eb965f2bca4464e"
SIZE = 2497280736

if DESTINATION.exists():
    raise RuntimeError("Catalog v2 already exists")

metadata = json.loads(
    (
        STAGING /
        "qwen3-4b-instruct-2507-metadata.json"
    ).read_text()
)

assert metadata["id"] == REPOSITORY
assert metadata["sha"] == REVISION
assert metadata["private"] is False
assert metadata["gated"] is False

assert metadata["gguf"]["architecture"] == "qwen3"
assert metadata["gguf"]["context_length"] >= 32768

template = metadata["gguf"]["chat_template"]

assert "<tool_call>" in template
assert "<tool_response>" in template

matches = [
    item for item in metadata["siblings"]
    if item["rfilename"] == FILENAME
]

assert len(matches) == 1

artifact = matches[0]

assert artifact["size"] == SIZE
assert artifact["lfs"]["size"] == SIZE
assert artifact["lfs"]["sha256"] == SHA256

model = {
    "id": "qwen3-4b-instruct-2507-q4_k_m",
    "name": "Qwen3-4B-Instruct-2507",
    "repository": REPOSITORY,
    "revision": REVISION,
    "license": "apache-2.0",
    "format": "gguf",
    "architecture": "qwen3",
    "quantization": "Q4_K_M",
    "parameters": 4022468096,
    "context_tokens": 32768,
    "default_context_tokens": 8192,
    "download_bytes": SIZE,
    "required_disk_bytes": SIZE + 1024**3,
    "recommended_vram_bytes": 8 * 1024**3,
    "entry_file": FILENAME,
    "files": [
        {
            "filename": FILENAME,
            "sha256": SHA256,
            "size": SIZE,
            "shard_index": 1,
            "shard_count": 1,
        }
    ],
}

def verify(message, signature):
    subprocess.run([
        "openssl", "pkeyutl",
        "-verify", "-rawin",
        "-pubin",
        "-inkey", str(PUBLIC_KEY),
        "-in", str(message),
        "-sigfile", str(signature),
    ], check=True)

envelope = json.loads(CURRENT.read_text())

old_payload = base64.b64decode(
    envelope["payload"], validate=True
)

old_signature = base64.b64decode(
    envelope["signature"], validate=True
)

assert len(old_signature) == 64

with tempfile.TemporaryDirectory() as directory:
    directory = Path(directory)

    message = directory / "message.bin"
    signature = directory / "signature.bin"

    message.write_bytes(DOMAIN + old_payload)
    signature.write_bytes(old_signature)

    verify(message, signature)

    print("[OK] Existing catalog signature verified")

    catalog = json.loads(old_payload)

    assert catalog["schema"] == 1
    assert catalog["kind"] == "model_catalog"
    assert catalog["channel"] == "dev"
    assert catalog["sequence"] == 1

    assert all(
        item["id"] != model["id"]
        for item in catalog["models"]
    )

    catalog["sequence"] = 2

    catalog["published_at"] = datetime.now(
        timezone.utc
    ).isoformat()

    catalog["models"].append(model)

    payload = json.dumps(
        catalog,
        sort_keys=True,
        separators=(",", ":"),
    ).encode()

    message.write_bytes(DOMAIN + payload)

    subprocess.run([
        "openssl", "pkeyutl",
        "-sign", "-rawin",
        "-inkey", str(PRIVATE_KEY),
        "-in", str(message),
        "-out", str(signature),
    ], check=True)

    verify(message, signature)

    signature_bytes = signature.read_bytes()

assert len(signature_bytes) == 64

new_envelope = {
    "payload": base64.b64encode(payload).decode(),
    "signature": base64.b64encode(signature_bytes).decode(),
}

fd, temporary = tempfile.mkstemp(
    prefix=".model-catalog-v2-",
    dir=STAGING,
)

try:
    with os.fdopen(fd, "w") as output:
        json.dump(new_envelope, output, indent=2)
        output.flush()
        os.fsync(output.fileno())

    os.link(temporary, DESTINATION)

finally:
    Path(temporary).unlink(missing_ok=True)

print("=" * 70)
print("CATALOG SEQUENCE:", catalog["sequence"])

for item in catalog["models"]:
    print(
        "MODEL:", item["id"],
        "| BYTES:", item["download_bytes"]
    )

print("SIGNATURE: VERIFIED")
print("DESTINATION:", DESTINATION)
print("SIGNED MODEL CATALOG V2 READY")
