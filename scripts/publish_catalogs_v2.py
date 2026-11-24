#!/usr/bin/env python3

import base64
import hashlib
import json
import os
import subprocess
import tempfile

from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent

STAGING = ROOT / "data/runtime-staging"
RELEASES = ROOT / "releases"
PUBLIC_KEY = ROOT / "internal/trust/public.pem"

ARTIFACTS = RELEASES / "artifacts/sha256"

# Reuse the verified content-addressed artifact
# publication implementation.

source = (
    ROOT / "scripts/publish_runtime_artifacts.py"
).read_text()

definitions = source.split(
    "\ncatalog_bytes = CATALOG.read_bytes()",
    1,
)[0]

namespace = {
    "__file__": str(
        ROOT / "scripts/publish_runtime_artifacts.py"
    )
}

exec(
    compile(
        definitions,
        "artifact_publisher_helpers",
        "exec",
    ),
    namespace,
)

publish_file = namespace["publish_file"]

def verify_catalog(path, kind):
    raw = path.read_bytes()

    assert 0 < len(raw) <= 512 * 1024

    envelope = json.loads(raw)

    payload = base64.b64decode(
        envelope["payload"], validate=True
    )

    signature = base64.b64decode(
        envelope["signature"], validate=True
    )

    assert len(signature) == 64

    domain = (
        b"AICluster/ModelCatalog/v1\x00"
        if kind == "model_catalog"
        else b""
    )

    with tempfile.TemporaryDirectory() as tmp:
        tmp = Path(tmp)

        message = tmp / "message.bin"
        signature_path = tmp / "signature.bin"

        message.write_bytes(domain + payload)
        signature_path.write_bytes(signature)

        subprocess.run([
            "openssl", "pkeyutl",
            "-verify", "-rawin", "-pubin",
            "-inkey", str(PUBLIC_KEY),
            "-in", str(message),
            "-sigfile", str(signature_path),
        ], check=True)

    catalog = json.loads(payload)

    assert catalog["schema"] == 1
    assert catalog["kind"] == kind
    assert catalog["channel"] == "dev"
    assert 0 < catalog["sequence"] < 2**63

    return raw, payload, catalog


def publish_catalog(source, destination, kind):
    raw, payload, catalog = verify_catalog(
        source, kind
    )

    destination.parent.mkdir(
        parents=True,
        exist_ok=True,
        mode=0o755,
    )

    if destination.is_symlink():
        raise RuntimeError(
            "Unsafe catalog destination"
        )

    if destination.exists():

        _, old_payload, old = verify_catalog(
            destination, kind
        )

        if catalog["sequence"] < old["sequence"]:
            raise RuntimeError(
                "Catalog downgrade rejected"
            )

        if catalog["sequence"] == old["sequence"]:
            if payload != old_payload:
                raise RuntimeError(
                    "Conflicting catalog sequence"
                )

            print("Catalog already published:", destination)
            return

    fd, temporary = tempfile.mkstemp(
        prefix=".catalog-",
        dir=destination.parent,
    )

    try:
        with os.fdopen(fd, "wb") as output:
            output.write(raw)
            output.flush()
            os.fsync(output.fileno())

        os.chmod(temporary, 0o644)

        os.replace(temporary, destination)

        directory = os.open(
            destination.parent,
            os.O_RDONLY | os.O_DIRECTORY,
        )

        try:
            os.fsync(directory)
        finally:
            os.close(directory)

    finally:
        Path(temporary).unlink(missing_ok=True)

    print("PUBLISHED:", destination)
    print("SEQUENCE:", catalog["sequence"])


runtime_source = STAGING / "catalog-v2.signed.json"

_, _, runtimes = verify_catalog(
    runtime_source,
    "runtime_catalog",
)

assert runtimes["sequence"] == 2
assert len(runtimes["runtimes"]) == 2

model_source = (
    ROOT / "data/model-staging/catalog.signed.json"
)

_, _, models = verify_catalog(
    model_source,
    "model_catalog",
)

assert models["sequence"] == 1
assert len(models["models"]) == 1

ARTIFACTS.mkdir(
    parents=True,
    exist_ok=True,
    mode=0o755,
)

for runtime in runtimes["runtimes"]:

    print("=" * 70)
    print("RUNTIME:", runtime["id"])

    toolkit = runtime["cuda_toolkit"]

    major = toolkit // 1000
    minor = (toolkit % 1000) // 10

    directory = STAGING / (
        f'{runtime["version"]}-cuda{major}.{minor}'
    )

    for package in runtime["packages"]:

        filename = package["filename"]
        digest = package["sha256"]
        size = package["size"]

        assert namespace["HASH_PATTERN"].fullmatch(digest)

        assert namespace["FILENAME_PATTERN"].fullmatch(
            filename
        )

        assert 0 < size <= 2 * 1024**3

        publish_file(
            directory / filename,
            ARTIFACTS / (digest + ".zip"),
            digest,
            size,
        )

publish_catalog(
    runtime_source,
    RELEASES / "runtimes/dev/catalog.json",
    "runtime_catalog",
)

publish_catalog(
    model_source,
    RELEASES / "models/dev/catalog.json",
    "model_catalog",
)

print("=" * 70)
print("RUNTIME ARTIFACTS VERIFIED")
print("RUNTIME CATALOG PUBLISHED")
print("MODEL CATALOG PUBLISHED")
print("PUBLICATION COMPLETE")
