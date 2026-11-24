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

PRIVATE_KEY = ROOT / "config/signing/update-private.pem"
PUBLIC_KEY = ROOT / "worker/update-public.pem"

OLD_CATALOG = (
    STAGING / "b12674-cuda13.5/catalog.signed.json"
)

DESTINATION = STAGING / "catalog-v2.signed.json"

assert not DESTINATION.exists(), \
    "Catalog sequence 2 already generated"

old = json.loads(OLD_CATALOG.read_bytes())

old_payload = base64.b64decode(
    old["payload"], validate=True
)

old_signature = base64.b64decode(
    old["signature"], validate=True
)

with tempfile.TemporaryDirectory() as tmp:
    tmp = Path(tmp)

    payload_file = tmp / "payload.bin"
    signature_file = tmp / "signature.bin"

    payload_file.write_bytes(old_payload)
    signature_file.write_bytes(old_signature)

    subprocess.run([
        "openssl", "pkeyutl",
        "-verify", "-rawin", "-pubin",
        "-inkey", str(PUBLIC_KEY),
        "-in", str(payload_file),
        "-sigfile", str(signature_file),
    ], check=True)

catalog = json.loads(old_payload)

assert catalog["schema"] == 1
assert catalog["sequence"] == 1
assert catalog["kind"] == "runtime_catalog"
assert catalog["channel"] == "dev"
assert len(catalog["runtimes"]) == 1

original = catalog["runtimes"][0]

assert original["id"] == \
    "llama-b12674-cuda13.5-win-amd64"

# Reuse existing ZIP inspection functions without
# executing the original catalog builder.

source = (
    ROOT / "scripts/build_runtime_catalog.py"
).read_text()

definitions = source.split(
    "\npackages = [", 1
)[0]

namespace = {
    "__file__": str(
        ROOT / "scripts/build_runtime_catalog.py"
    )
}

exec(compile(
    definitions,
    "runtime_catalog_helpers",
    "exec",
), namespace)

namespace["STAGING"] = STAGING / "b12674-cuda12.4"
namespace["seen"] = set()

packages = {
    "llama-b12674-bin-win-cuda-12.4-x64.zip":
        "18bd51ebbc9b6e367183debc609dd600dffe9ddf19b911c49ebd49d27b410e92",

    "cudart-llama-bin-win-cuda-12.4-x64.zip":
        "8c79a9b226de4b3cacfd1f83d24f962d0773be79f1e7b75c6af4ded7e32ae1d6",
}

inventory = [
    namespace["inspect_package"](name, digest)
    for name, digest in packages.items()
]

required = {
    "llama-server.exe",
    "llama-cli.exe",
    "llama-bench.exe",
    "llama.dll",
    "ggml.dll",
    "ggml-base.dll",
    "ggml-cuda.dll",
    "cublas64_12.dll",
    "cublaslt64_12.dll",
    "cudart64_12.dll",
}

assert required <= namespace["seen"]

download_bytes = sum(
    p["size"] for p in inventory
)

installed_bytes = sum(
    p["extracted_bytes"] for p in inventory
)

assert download_bytes == 749575319
assert installed_bytes == 1407955229

distribution = {
    "id": "llama-b12674-cuda12.4-win-amd64",
    "engine": "llama.cpp",
    "version": "b12674",
    "os": "windows",
    "arch": "amd64",
    "backend": "CUDA",

    "cuda_toolkit": 12040,
    "min_cuda_driver_api": 12040,
    "min_compute_major": 8,

    "download_bytes": download_bytes,
    "installed_bytes": installed_bytes,

    "required_disk_bytes":
        download_bytes +
        installed_bytes +
        512 * 1024**2,

    "packages": inventory,

    "executables": {
        "server": "llama-server.exe",
        "cli": "llama-cli.exe",
        "benchmark": "llama-bench.exe",
    },
}

catalog["sequence"] = 2

catalog["published_at"] = datetime.now(
    timezone.utc
).isoformat()

catalog["runtimes"].append(distribution)

payload = json.dumps(
    catalog,
    sort_keys=True,
    separators=(",", ":"),
).encode()

with tempfile.TemporaryDirectory() as tmp:
    tmp = Path(tmp)

    message = tmp / "payload.bin"
    signature = tmp / "signature.bin"

    message.write_bytes(payload)

    subprocess.run([
        "openssl", "pkeyutl",
        "-sign", "-rawin",
        "-inkey", str(PRIVATE_KEY),
        "-in", str(message),
        "-out", str(signature),
    ], check=True)

    subprocess.run([
        "openssl", "pkeyutl",
        "-verify", "-rawin", "-pubin",
        "-inkey", str(PUBLIC_KEY),
        "-in", str(message),
        "-sigfile", str(signature),
    ], check=True)

    envelope = {
        "payload": base64.b64encode(
            payload
        ).decode(),

        "signature": base64.b64encode(
            signature.read_bytes()
        ).decode(),
    }

fd, temporary = tempfile.mkstemp(
    prefix=".runtime-catalog-v2-",
    dir=STAGING,
)

try:
    with os.fdopen(fd, "w") as output:
        json.dump(envelope, output, indent=2)
        output.flush()
        os.fsync(output.fileno())

    os.link(temporary, DESTINATION)

finally:
    Path(temporary).unlink(missing_ok=True)

print("=" * 70)
print("CATALOG SEQUENCE:", catalog["sequence"])

for runtime in catalog["runtimes"]:
    print("=" * 70)
    print("RUNTIME:", runtime["id"])
    print("CUDA:", runtime["cuda_toolkit"])
    print("MIN DRIVER:", runtime["min_cuda_driver_api"])
    print("DOWNLOAD:", runtime["download_bytes"])
    print("INSTALLED:", runtime["installed_bytes"])
    print("DISK REQUIRED:", runtime["required_disk_bytes"])

print("=" * 70)
print("SIGNATURE VERIFIED")
print("CATALOG:", DESTINATION)
print("MULTI-RUNTIME CATALOG READY")
