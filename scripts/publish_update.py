import base64
import hashlib
import json
import os
import re
import shutil
import subprocess
import tempfile
import argparse
from pathlib import Path
from datetime import datetime, timezone

os.chdir(Path(__file__).resolve().parents[1])

parser = argparse.ArgumentParser()
parser.add_argument("version")
parser.add_argument("binary")
parser.add_argument("--sequence", type=int, required=True)
parser.add_argument("--channel", choices=["dev", "stable"], default="dev")
args = parser.parse_args()

from verify_worker_build import verify_worker_build

verify_worker_build(
    args.binary,
    args.version,
    args.sequence,
    args.channel,
)


if not re.fullmatch(r"\d+\.\d+\.\d+(-dev)?", args.version):
    raise SystemExit("Invalid version")

if args.sequence < 1:
    raise SystemExit("Invalid release sequence")

source = Path(args.binary)
if not source.is_file():
    raise SystemExit("Executable not found")

target = Path("releases/updates") / args.channel / "windows/amd64"
target.mkdir(parents=True, exist_ok=True)

filename = f"cluster-worker-{args.version}.exe"
binary = target / filename
manifest_path = target / "manifest.json"

if binary.exists():
    raise SystemExit("Release already exists")

if manifest_path.exists():
    old = json.loads(manifest_path.read_text())
    previous = json.loads(base64.b64decode(old["payload"]))
    if args.sequence <= previous["sequence"]:
        raise SystemExit("Release sequence must increase")

shutil.copyfile(source, binary)
binary.chmod(0o644)

with binary.open("rb") as f:
    digest = hashlib.file_digest(f, "sha256").hexdigest()

manifest = {
    "schema": 1,
    "version": args.version,
    "sequence": args.sequence,
    "channel": args.channel,
    "os": "windows",
    "arch": "amd64",
    "filename": filename,
    "size": binary.stat().st_size,
    "sha256": digest,
    "published_at": datetime.now(timezone.utc).isoformat()
}

payload = json.dumps(
    manifest, sort_keys=True, separators=(",", ":")
).encode()

with tempfile.TemporaryDirectory() as tmp:
    message = Path(tmp) / "payload.json"
    signature = Path(tmp) / "signature.bin"

    message.write_bytes(payload)

    subprocess.run([
        "openssl", "pkeyutl", "-sign", "-rawin",
        "-inkey", "config/signing/update-private.pem",
        "-in", str(message),
        "-out", str(signature)
    ], check=True)

    subprocess.run([
        "openssl", "pkeyutl", "-verify", "-rawin",
        "-pubin", "-inkey", "worker/update-public.pem",
        "-in", str(message),
        "-sigfile", str(signature)
    ], check=True)

    envelope = {
        "payload": base64.b64encode(payload).decode(),
        "signature": base64.b64encode(
            signature.read_bytes()
        ).decode()
    }

temporary = target / "manifest.json.tmp"
temporary.write_text(json.dumps(envelope, indent=2))
temporary.chmod(0o644)
os.replace(temporary, manifest_path)

print("Release:", args.version)
print("Sequence:", args.sequence)
print("Channel:", args.channel)
print("SHA256:", digest)
print("Size:", binary.stat().st_size, "bytes")
print("Signature: VERIFIED")
print("Manifest:", manifest_path)
