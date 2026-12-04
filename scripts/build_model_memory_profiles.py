#!/usr/bin/env python3

import argparse
import base64
import json
import subprocess
import tempfile

from pathlib import Path
from datetime import datetime, timezone

from extract_gguf_metadata import attention_geometry


MIB = 1024 * 1024

DOMAIN = b"AICluster/ModelCatalog/v1\x00"

MAX_MEMORY = 512 * 1024**3


def require(condition, message):

    if not condition:
        raise ValueError(message)


def load_catalog(path, public_key):

    envelope = json.loads(path.read_text())

    payload = base64.b64decode(
        envelope["payload"], validate=True
    )

    signature = base64.b64decode(
        envelope["signature"], validate=True
    )

    require(
        len(signature) == 64,
        "Invalid catalog signature length",
    )

    with tempfile.TemporaryDirectory() as directory:

        directory = Path(directory)

        message = directory / "message.bin"
        sig = directory / "signature.bin"

        message.write_bytes(DOMAIN + payload)
        sig.write_bytes(signature)

        subprocess.run([
            "openssl", "pkeyutl",
            "-verify",
            "-rawin",
            "-pubin",
            "-inkey", str(public_key),
            "-in", str(message),
            "-sigfile", str(sig),
        ], check=True)

    catalog = json.loads(payload)

    require(
        catalog["schema"] == 1
        and catalog["kind"] == "model_catalog"
        and catalog["channel"] == "dev",
        "Unexpected catalog identity",
    )

    return catalog


def estimate(profile, context):

    alignment = profile["context_alignment"]

    aligned = (
        (context + alignment - 1)
        // alignment
    ) * alignment

    return (
        profile["weights_bytes"]
        + profile["fixed_bytes"]
        + aligned * profile["kv_bytes_per_token"]
    )


def unique(items, field, value):

    matches = [
        item for item in items
        if item[field] == value
    ]

    require(
        len(matches) == 1,
        f"Missing or ambiguous verification: {value}",
    )

    return matches[0]


def build_profile(model, remote, local, metadata):

    # Initially support single-artifact models.
    # Split artifacts need complete inventory verification.

    require(
        len(model["files"]) == 1,
        "Multi-artifact profiling not implemented",
    )

    artifact = model["files"][0]

    require(
        artifact["filename"] == model["entry_file"]
        and artifact["shard_count"] == 1,
        "Invalid single-artifact inventory",
    )

    require(
        local["filename"] == remote["filename"]
        == artifact["filename"],
        "Filename mismatch",
    )

    require(
        local["bytes"] == remote["bytes"]
        == artifact["size"] == model["download_bytes"],
        "Artifact size mismatch",
    )

    require(
        local["sha256"]
        == remote["expected_full_sha256"]
        == artifact["sha256"]
        == metadata["artifact_sha256"],
        "Artifact hash mismatch",
    )

    require(
        local["prefix_bytes"] == remote["prefix_bytes"]
        and local["prefix_sha256"] == remote["prefix_sha256"]
        and remote["metadata_consistent"] is True,
        "Metadata prefix verification failed",
    )

    require(
        metadata["metadata_bytes"] <= local["prefix_bytes"]
        and metadata["revision"] == model["revision"]
        and metadata["repository"] == model["repository"]
        and metadata["model_id"] == model["id"],
        "Metadata identity mismatch",
    )

    geometry = attention_geometry(
        metadata["metadata"]
    )

    require(
        geometry == metadata["attention_geometry"]
        == remote["attention_geometry"],
        "Attention geometry mismatch",
    )

    require(
        geometry["supported"]
        and geometry["architecture"] == model["architecture"],
        "Unsupported attention architecture",
    )

    native_context = metadata["metadata"].get(
        model["architecture"] + ".context_length"
    )

    require(
        type(native_context) is int
        and native_context >= model["context_tokens"],
        "Invalid native context capacity",
    )

    # Provisional baseline:
    # - Artifact size as weight-memory estimate.
    # - Conventional uniform attention with FP16 KV.
    # - Context alignment of 256.
    # - Runtime-dependent compute allocations not yet
    #   characterized; do not claim zero allocation.

    profile = {
        "schema": 1,
        "weights_bytes": artifact["size"],
        "kv_bytes_per_token": geometry["kv_bytes_per_token"],
        "fixed_bytes": 0,
        "context_alignment": 256,
        "cache_type_k": "f16",
        "cache_type_v": "f16",
    }

    require(
        estimate(profile, model["context_tokens"])
        <= MAX_MEMORY,
        "Model memory exceeds supported limit",
    )

    return profile


def main():

    parser = argparse.ArgumentParser()

    parser.add_argument(
        "--catalog", type=Path, required=True
    )

    parser.add_argument(
        "--public-key", type=Path, required=True
    )

    parser.add_argument(
        "--profiles-dir", type=Path, required=True
    )

    parser.add_argument(
        "--output", type=Path, required=True
    )

    args = parser.parse_args()

    catalog = load_catalog(
        args.catalog,
        args.public_key,
    )

    remote = json.loads(
        (
            args.profiles_dir /
            "prefix-verification.json"
        ).read_text()
    )

    local = json.loads(
        (
            args.profiles_dir /
            "local-verification.json"
        ).read_text()
    )

    old_sequence = catalog["sequence"]

    for model in catalog["models"]:

        require(
            "memory_profile" not in model,
            "Model already has a memory profile",
        )

        metadata = json.loads(
            (
                args.profiles_dir /
                (model["id"] + ".metadata.json")
            ).read_text()
        )

        remote_item = unique(
            remote, "model_id", model["id"]
        )

        local_item = unique(
            local, "filename", model["entry_file"]
        )

        profile = build_profile(
            model,
            remote_item,
            local_item,
            metadata,
        )

        model["memory_profile"] = profile

        print("\n===== MODEL:", model["id"], "=====")

        print(json.dumps(profile, indent=2))

        for context in (
            1024, 4096, 8192, 16384, 32768
        ):

            if context > model["context_tokens"]:
                continue

            allocated = estimate(
                profile, context
            )

            required = allocated + 768 * MIB

            print(
                f"Context={context:5d} | "
                f"Model+KV={allocated/MIB:.2f} MiB | "
                f"Admission={required/MIB:.2f} MiB"
            )

    catalog["sequence"] = old_sequence + 1

    catalog["published_at"] = datetime.now(
        timezone.utc
    ).isoformat()

    with args.output.open("x") as file:

        json.dump(
            catalog,
            file,
            indent=2,
        )

    print("\nCATALOG SEQUENCE:", catalog["sequence"])
    print("CANDIDATE:", args.output)
    print("STATUS: UNSIGNED / NOT PUBLISHED")


if __name__ == "__main__":
    main()
