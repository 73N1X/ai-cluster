#!/usr/bin/env python3

import argparse
import hashlib
import json
import os
import re
import subprocess
import shlex

from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent

GO = ROOT / "toolchain/go/bin/go"

parser = argparse.ArgumentParser()

parser.add_argument("version")
parser.add_argument("--sequence", type=int, required=True)
parser.add_argument("--channel", choices=["dev", "stable"], required=True)

args = parser.parse_args()

if not re.fullmatch(r"\d+\.\d+\.\d+(-dev)?", args.version):
    raise SystemExit("Invalid version")

if args.sequence <= 0:
    raise SystemExit("Invalid release sequence")

if args.version.endswith("-dev") != (args.channel == "dev"):
    raise SystemExit("Version/channel mismatch")

source = (ROOT / "worker/main.go").read_text()

if f'const Version = "{args.version}"' not in source:
    raise SystemExit("Worker source version mismatch")

master = "https://clusternode.prestapp.xyz"

if args.channel == "dev":
    master += "/dev"

flags = " ".join([
    "-s",
    "-w",
    f"-X main.defaultMaster={master}",
    f"-X main.updateChannel={args.channel}",
    f"-X main.releaseSequence={args.sequence}",
])

environment = os.environ.copy()

environment.update({
    "CGO_ENABLED": "0",
    "GOOS": "windows",
    "GOARCH": "amd64",
    "GOAMD64": "v1",
    "GOFLAGS": "",
})

binary = ROOT / "bin" / f"cluster-worker-v{args.version}.exe"

binary.parent.mkdir(parents=True, exist_ok=True)

temporary = binary.with_suffix(".building.exe")

if binary.exists() or temporary.exists():
    raise SystemExit("Build destination already exists")

print("===== WORKER RELEASE BUILD =====")
print("VERSION:", args.version)
print("CHANNEL:", args.channel)
print("SEQUENCE:", args.sequence)
print("MASTER:", master)
print("LDFLAGS:", flags)

try:
    subprocess.run([
        str(GO),
        "build",
        "-ldflags", flags,
        "-o", str(temporary),
        "./worker",
    ], cwd=ROOT, env=environment, check=True)

    info = subprocess.check_output([
        str(GO), "version", "-m", str(temporary)
    ], text=True, cwd=ROOT)

    settings = {}

    for line in info.splitlines():
        parts = line.strip().split("\t")

        if len(parts) == 2 and parts[0] == "build":
            key, _, value = parts[1].partition("=")
            settings[key] = value

    if shlex.split(settings.get("-ldflags", "")) != [flags]:
        raise RuntimeError("Embedded linker flags verification failed")

    for key, value in {
        "GOOS": "windows",
        "GOARCH": "amd64",
        "CGO_ENABLED": "0",
    }.items():

        if settings.get(key) != value:
            raise RuntimeError(f"Invalid build setting: {key}")

    with temporary.open("rb") as f:
        digest = hashlib.file_digest(f, "sha256").hexdigest()

    metadata = {
        "version": args.version,
        "sequence": args.sequence,
        "channel": args.channel,
        "master": master,
        "filename": binary.name,
        "sha256": digest,
        "size": temporary.stat().st_size,
        "ldflags": flags,
    }

    os.replace(temporary, binary)

    binary.with_suffix(".build.json").write_text(
        json.dumps(metadata, indent=4) + "\n"
    )

    print(json.dumps(metadata, indent=4))
    print("===== WORKER RELEASE BUILD VERIFIED =====")

finally:
    temporary.unlink(missing_ok=True)
