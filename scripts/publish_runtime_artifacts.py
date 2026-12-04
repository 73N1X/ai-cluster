#!/usr/bin/env python3

import base64
import hashlib
import json
import os
import re
import shutil
import subprocess
import tempfile

from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent

SOURCE = ROOT / "data/runtime-staging/b12674-cuda13.5"

ARTIFACTS = ROOT / "releases/artifacts/sha256"

CATALOGS = ROOT / "releases/runtimes/dev"

PUBLIC_KEY = ROOT / "worker/update-public.pem"

CATALOG = SOURCE / "catalog.signed.json"

HASH_PATTERN = re.compile(r"^[a-f0-9]{64}$")

FILENAME_PATTERN = re.compile(
    r"^[A-Za-z0-9][A-Za-z0-9._-]{0,127}\.zip$"
)


def sha256_file(path):
    digest = hashlib.sha256()

    with path.open("rb") as stream:
        while True:
            block = stream.read(1024 * 1024)

            if not block:
                break

            digest.update(block)

    return digest.hexdigest()


def publish_file(source, destination, expected_hash, expected_size):
    if source.stat().st_size != expected_size:
        raise RuntimeError(f"Source size mismatch: {source}")

    if sha256_file(source) != expected_hash:
        raise RuntimeError(f"Source hash mismatch: {source}")

    if destination.is_symlink():
        raise RuntimeError("Unsafe destination")

    if destination.exists():
        if (
            destination.is_file()
            and destination.stat().st_size == expected_size
            and sha256_file(destination) == expected_hash
        ):
            print(f"Reused: {destination.name}")
            return

        raise RuntimeError(
            f"Existing artifact invalid: {destination}"
        )

    fd, temporary = tempfile.mkstemp(
        prefix=".artifact-",
        dir=destination.parent,
    )

    temporary = Path(temporary)

    try:
        with os.fdopen(fd, "wb") as output:
            with source.open("rb") as input_file:
                shutil.copyfileobj(
                    input_file,
                    output,
                    length=1024 * 1024,
                )

            output.flush()
            os.fsync(output.fileno())

        if temporary.stat().st_size != expected_size:
            raise RuntimeError("Published size mismatch")

        if sha256_file(temporary) != expected_hash:
            raise RuntimeError("Published hash mismatch")

        temporary.chmod(0o644)

        os.link(temporary, destination)

        print(f"Published: {destination.name}")

    finally:
        temporary.unlink(missing_ok=True)


catalog_bytes = CATALOG.read_bytes()

envelope = json.loads(catalog_bytes)

payload = base64.b64decode(
    envelope["payload"], validate=True
)

signature = base64.b64decode(
    envelope["signature"], validate=True
)

with tempfile.TemporaryDirectory() as temporary:
    temporary = Path(temporary)

    payload_path = temporary / "payload.json"
    signature_path = temporary / "signature.bin"

    payload_path.write_bytes(payload)
    signature_path.write_bytes(signature)

    subprocess.run([
        "openssl", "pkeyutl",
        "-verify",
        "-rawin",
        "-pubin",
        "-inkey", str(PUBLIC_KEY),
        "-in", str(payload_path),
        "-sigfile", str(signature_path),
    ], check=True)

catalog = json.loads(payload)

if (
    catalog["schema"] != 1
    or catalog["kind"] != "runtime_catalog"
    or catalog["channel"] != "dev"
    or catalog["sequence"] != 1
    or len(catalog["runtimes"]) != 1
):
    raise RuntimeError("Unexpected runtime catalog")

runtime = catalog["runtimes"][0]

if runtime["id"] != "llama-b12674-cuda13.5-win-amd64":
    raise RuntimeError("Unexpected runtime distribution")

ARTIFACTS.mkdir(parents=True, exist_ok=True, mode=0o755)
CATALOGS.mkdir(parents=True, exist_ok=True, mode=0o755)

for package in runtime["packages"]:
    filename = package["filename"]
    digest = package["sha256"]
    size = package["size"]

    if not HASH_PATTERN.fullmatch(digest):
        raise RuntimeError("Invalid artifact hash")

    if not FILENAME_PATTERN.fullmatch(filename):
        raise RuntimeError("Invalid artifact filename")

    if not 0 < size <= 2 * 1024**3:
        raise RuntimeError("Invalid artifact size")

    publish_file(
        SOURCE / filename,
        ARTIFACTS / (digest + ".zip"),
        digest,
        size,
    )

destination = CATALOGS / "catalog.json"

if destination.exists():
    if destination.read_bytes() != catalog_bytes:
        raise RuntimeError(
            "Conflicting catalog already published"
        )

    print("Catalog already published")

else:
    fd, temporary = tempfile.mkstemp(
        prefix=".catalog-",
        dir=CATALOGS,
    )

    temporary = Path(temporary)

    try:
        with os.fdopen(fd, "wb") as output:
            output.write(catalog_bytes)
            output.flush()
            os.fsync(output.fileno())

        temporary.chmod(0o644)

        os.link(temporary, destination)

    finally:
        temporary.unlink(missing_ok=True)

    print("Signed catalog published")

print("=" * 65)
print("Runtime:", runtime["id"])
print("Catalog sequence:", catalog["sequence"])
print("Packages:", len(runtime["packages"]))
print("Total bytes:", runtime["download_bytes"])
print("PUBLICATION COMPLETE")
