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

REPOSITORY = "Qwen/Qwen2.5-Coder-7B-Instruct-GGUF"

REVISION = "13fb94bfda8c8cf22497dc57b78f391a9acb426a"

FILENAME = "qwen2.5-coder-7b-instruct-q4_k_m.gguf"

SHA256 = "509287f78cb4d4cf6b3843734733b914b2c158e43e22a7f4bf5e963800894d3c"

SIZE = 4683073536

metadata = json.loads(
    (
        STAGING /
        "qwen2.5-coder-7b-metadata.json"
    ).read_text()
)

assert metadata["id"] == REPOSITORY
assert metadata["sha"] == REVISION
assert metadata["private"] is False
assert metadata["gated"] is False

assert (
    metadata["cardData"]["license"]
    == "apache-2.0"
)

matches = [
    f for f in metadata["siblings"]
    if f["rfilename"] == FILENAME
]

assert len(matches) == 1

artifact = matches[0]

assert artifact["size"] == SIZE
assert artifact["lfs"]["size"] == SIZE
assert artifact["lfs"]["sha256"] == SHA256

model = {
    "id": "qwen2.5-coder-7b-instruct-q4_k_m",
    "name": "Qwen2.5-Coder-7B-Instruct",

    "repository": REPOSITORY,
    "revision": REVISION,
    "license": "apache-2.0",

    "format": "gguf",
    "architecture": "qwen2",
    "quantization": "Q4_K_M",

    "parameters": 7600000000,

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

catalog = {
    "schema": 1,
    "kind": "model_catalog",
    "sequence": 1,
    "channel": "dev",

    "published_at": datetime.now(
        timezone.utc
    ).isoformat(),

    "models": [model],
}

destination = STAGING / "catalog.signed.json"

published = ROOT / "releases/models/dev/catalog.json"

if destination.exists() or published.exists():
    raise RuntimeError(
        "Catalog already exists; refusing to overwrite sequence 1"
    )

payload = json.dumps(
    catalog,
    sort_keys=True,
    separators=(",", ":"),
).encode()

with tempfile.TemporaryDirectory() as tmp:
    tmp = Path(tmp)

    message = tmp / "message.bin"
    signature = tmp / "signature.bin"

    message.write_bytes(DOMAIN + payload)

    subprocess.run([
        "openssl", "pkeyutl",
        "-sign",
        "-rawin",
        "-inkey", str(PRIVATE_KEY),
        "-in", str(message),
        "-out", str(signature),
    ], check=True)

    subprocess.run([
        "openssl", "pkeyutl",
        "-verify",
        "-rawin",
        "-pubin",
        "-inkey", str(PUBLIC_KEY),
        "-in", str(message),
        "-sigfile", str(signature),
    ], check=True)

    signature_bytes = signature.read_bytes()

assert len(signature_bytes) == 64

envelope = {
    "payload": base64.b64encode(
        payload
    ).decode(),

    "signature": base64.b64encode(
        signature_bytes
    ).decode(),
}

fd, temporary = tempfile.mkstemp(
    prefix=".model-catalog-",
    dir=STAGING,
)

try:
    with os.fdopen(fd, "w") as output:
        json.dump(envelope, output, indent=2)
        output.flush()
        os.fsync(output.fileno())

    os.link(temporary, destination)

finally:
    Path(temporary).unlink(missing_ok=True)

print("=" * 70)
print("MODEL:", model["id"])
print("REPOSITORY:", REPOSITORY)
print("REVISION:", REVISION)
print("SHA256:", SHA256)
print("BYTES:", SIZE)
print("CATALOG SEQUENCE:", catalog["sequence"])
print("SIGNATURE DOMAIN: AICluster/ModelCatalog/v1")
print("CATALOG:", destination)
print("SIGNED MODEL CATALOG READY")
