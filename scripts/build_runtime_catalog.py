#!/usr/bin/env python3

import base64
import hashlib
import json
import os
import re
import stat
import subprocess
import tempfile
import zipfile

from datetime import datetime, timezone
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent

STAGING = (
    ROOT / "data/runtime-staging/b12674-cuda13.5"
)

PRIVATE_KEY = (
    ROOT / "config/signing/update-private.pem"
)

PUBLIC_KEY = ROOT / "worker/update-public.pem"

PACKAGES = {
    "llama-b12674-bin-win-cuda-13.5-x64.zip":
        "fb22f6a8314e00a65befb604e717146c453751815a62454eb5bd4a608d07ec10",

    "cudart-llama-bin-win-cuda-13.5-x64.zip":
        "c2bf4cc202bfbaaa7a0b75f5082457c3811326947bb216059b72839d844e9cba",
}

SAFE_FILENAME = re.compile(
    r"^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$"
)

RESERVED = {
    "CON", "PRN", "AUX", "NUL",
    *[f"COM{i}" for i in range(1, 10)],
    *[f"LPT{i}" for i in range(1, 10)],
}

seen = set()


def sha256_stream(stream):
    digest = hashlib.sha256()

    while True:
        data = stream.read(1024 * 1024)

        if not data:
            break

        digest.update(data)

    return digest.hexdigest()


def sha256_file(path):
    with path.open("rb") as stream:
        return sha256_stream(stream)


def inspect_package(filename, expected_hash):
    path = STAGING / filename

    actual_hash = sha256_file(path)

    if actual_hash != expected_hash:
        raise RuntimeError(f"SHA256 mismatch: {filename}")

    files = []
    extracted = 0

    with zipfile.ZipFile(path) as archive:
        entries = archive.infolist()

        if len(entries) > 256:
            raise RuntimeError("Too many ZIP entries")

        for entry in entries:
            name = entry.filename

            if entry.is_dir():
                raise RuntimeError(
                    f"Unexpected directory: {name}"
                )

            if not SAFE_FILENAME.fullmatch(name):
                raise RuntimeError(
                    f"Unsafe filename: {name}"
                )

            if name.endswith("."):
                raise RuntimeError(
                    f"Invalid Windows filename: {name}"
                )

            if name.split(".")[0].upper() in RESERVED:
                raise RuntimeError(
                    f"Reserved Windows filename: {name}"
                )

            mode = entry.external_attr >> 16
            file_type = stat.S_IFMT(mode)

            if file_type not in (0, stat.S_IFREG):
                raise RuntimeError(
                    f"Unsupported file type: {name}"
                )

            key = name.lower()

            if key in seen:
                raise RuntimeError(
                    f"Duplicate filename: {name}"
                )

            seen.add(key)

            if entry.file_size > 1024**3:
                raise RuntimeError(
                    f"File too large: {name}"
                )

            extracted += entry.file_size

            if extracted > 2 * 1024**3:
                raise RuntimeError(
                    "Extracted package exceeds limit"
                )

            with archive.open(entry) as stream:
                digest = sha256_stream(stream)

            files.append({
                "path": name,
                "size": entry.file_size,
                "sha256": digest,
            })

    print(
        f"Verified: {filename} | "
        f"{len(files)} files"
    )

    return {
        "filename": filename,
        "sha256": actual_hash,
        "size": path.stat().st_size,
        "extracted_bytes": extracted,
        "files": sorted(
            files,
            key=lambda f: f["path"].lower(),
        ),
    }


packages = [
    inspect_package(filename, digest)
    for filename, digest in PACKAGES.items()
]

required = {
    "llama-server.exe",
    "llama-cli.exe",
    "llama-bench.exe",
    "llama.dll",
    "ggml.dll",
    "ggml-base.dll",
    "ggml-cuda.dll",
    "cublas64_13.dll",
    "cublaslt64_13.dll",
    "cudart64_13.dll",
}

missing = required - seen

if missing:
    raise RuntimeError(
        f"Missing runtime files: {sorted(missing)}"
    )

download_bytes = sum(
    p["size"] for p in packages
)

installed_bytes = sum(
    p["extracted_bytes"] for p in packages
)

catalog = {
    "schema": 1,
    "kind": "runtime_catalog",
    "sequence": 1,
    "channel": "dev",
    "published_at": datetime.now(
        timezone.utc
    ).isoformat(),

    "runtimes": [
        {
            "id": "llama-b12674-cuda13.5-win-amd64",
            "engine": "llama.cpp",
            "version": "b12674",
            "os": "windows",
            "arch": "amd64",
            "backend": "CUDA",

            "cuda_toolkit": 13050,
            "min_cuda_driver_api": 13050,
            "min_compute_major": 8,

            "download_bytes": download_bytes,
            "installed_bytes": installed_bytes,

            "required_disk_bytes":
                download_bytes +
                installed_bytes +
                512 * 1024**2,

            "packages": packages,

            "executables": {
                "server": "llama-server.exe",
                "cli": "llama-cli.exe",
                "benchmark": "llama-bench.exe",
            },
        }
    ],
}

payload = json.dumps(
    catalog,
    sort_keys=True,
    separators=(",", ":"),
).encode("utf-8")

os.umask(0o077)

with tempfile.TemporaryDirectory() as tmp:
    tmp = Path(tmp)

    payload_file = tmp / "payload.json"
    signature_file = tmp / "signature.bin"

    payload_file.write_bytes(payload)

    subprocess.run([
        "openssl", "pkeyutl",
        "-sign",
        "-rawin",
        "-inkey", str(PRIVATE_KEY),
        "-in", str(payload_file),
        "-out", str(signature_file),
    ], check=True)

    subprocess.run([
        "openssl", "pkeyutl",
        "-verify",
        "-rawin",
        "-pubin",
        "-inkey", str(PUBLIC_KEY),
        "-in", str(payload_file),
        "-sigfile", str(signature_file),
    ], check=True)

    envelope = {
        "payload": base64.b64encode(
            payload
        ).decode("ascii"),

        "signature": base64.b64encode(
            signature_file.read_bytes()
        ).decode("ascii"),
    }

    destination = STAGING / "catalog.signed.json"
    pending = STAGING / "catalog.signed.json.tmp"

    pending.write_text(
        json.dumps(envelope, indent=2) + "\n",
        encoding="utf-8",
    )

    os.replace(pending, destination)

print("=" * 65)
print("Runtime:", catalog["runtimes"][0]["id"])
print("Packages:", len(packages))
print("Files:", len(seen))
print("Download bytes:", download_bytes)
print("Installed bytes:", installed_bytes)
print("Signature: VERIFIED")
print("Catalog:", destination)
