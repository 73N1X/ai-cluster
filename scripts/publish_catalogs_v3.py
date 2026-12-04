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



runtime_source = STAGING / "catalog-v3.signed.json"

destination = RELEASES / "runtimes/dev/catalog.json"

_, _, current = verify_catalog(
    destination,
    "runtime_catalog",
)

_, _, candidate = verify_catalog(
    runtime_source,
    "runtime_catalog",
)

assert current["sequence"] == 2
assert candidate["sequence"] == 3

old_runtimes = {
    r["id"]: r for r in current["runtimes"]
}

new_runtimes = {
    r["id"]: r for r in candidate["runtimes"]
}

assert len(old_runtimes) == 2
assert len(new_runtimes) == 3

for runtime_id, runtime in old_runtimes.items():

    assert new_runtimes[runtime_id] == runtime, (
        "Existing CUDA distribution changed"
    )

vulkan = new_runtimes[
    "llama-b12674-vulkan-win-amd64"
]

assert vulkan["backend"] == "Vulkan"

for runtime in candidate["runtimes"]:

    for package in runtime["packages"]:

        digest = package["sha256"]

        assert namespace["HASH_PATTERN"].fullmatch(digest)

        artifact = ARTIFACTS / (digest + ".zip")

        assert artifact.is_file()
        assert not artifact.is_symlink()

        assert artifact.stat().st_size == package["size"]

        assert namespace["sha256_file"](artifact) == digest

        print("ARTIFACT VERIFIED:", artifact.name)

if "--publish" not in __import__("sys").argv:

    print("CATALOG 3 PREFLIGHT PASS")
    print("ACTIVE CATALOG UNCHANGED")

else:

    publish_catalog(
        runtime_source,
        destination,
        "runtime_catalog",
    )

    print("RUNTIME CATALOG 3 PUBLISHED")
