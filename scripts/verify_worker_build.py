#!/usr/bin/env python3

import hashlib
import json
import subprocess
import shlex

from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
GO = ROOT / "toolchain/go/bin/go"


def verify_worker_build(binary, version, sequence, channel):

    binary = Path(binary)

    metadata_path = binary.with_suffix(".build.json")

    if not metadata_path.is_file():
        raise SystemExit("Missing verified build metadata")

    metadata = json.loads(metadata_path.read_text())

    master = "https://clusternode.prestapp.xyz"

    if channel == "dev":
        master += "/dev"

    if version.endswith("-dev") != (channel == "dev"):
        raise SystemExit("Release version/channel mismatch")

    with binary.open("rb") as f:
        digest = hashlib.file_digest(f, "sha256").hexdigest()

    expected = {
        "version": version,
        "sequence": sequence,
        "channel": channel,
        "master": master,
        "filename": binary.name,
        "sha256": digest,
        "size": binary.stat().st_size,
    }

    for key, value in expected.items():

        if metadata.get(key) != value:
            raise SystemExit(
                f"Worker build metadata mismatch: {key}"
            )

    info = subprocess.check_output([
        str(GO), "version", "-m", str(binary)
    ], text=True)

    settings = {}

    for line in info.splitlines():
        parts = line.strip().split("\t")

        if len(parts) == 2 and parts[0] == "build":
            key, _, value = parts[1].partition("=")
            settings[key] = value

    flags = " ".join([
        "-s",
        "-w",
        f"-X main.defaultMaster={master}",
        f"-X main.updateChannel={channel}",
        f"-X main.releaseSequence={sequence}",
    ])

    if shlex.split(settings.get("-ldflags", "")) != [flags]:
        raise SystemExit("Worker linker configuration mismatch")

    if metadata.get("ldflags") != flags:
        raise SystemExit("Worker linker metadata mismatch")

    if settings.get("GOOS") != "windows":
        raise SystemExit("Invalid Worker operating system")

    if settings.get("GOARCH") != "amd64":
        raise SystemExit("Invalid Worker architecture")

    if settings.get("CGO_ENABLED") != "0":
        raise SystemExit("Invalid Worker CGO configuration")

    print("Release build configuration verified")
    print("Master:", master)
    print("Channel:", channel)
    print("Sequence:", sequence)
    print("SHA256:", digest)
