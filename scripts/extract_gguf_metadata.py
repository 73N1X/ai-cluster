#!/usr/bin/env python3

import argparse
import base64
import json
import re
import struct
import urllib.request

from pathlib import Path
from urllib.parse import quote


MAX_METADATA_BYTES = 32 * 1024 * 1024

MAX_METADATA_ENTRIES = 100000

MAX_ARRAY_ENTRIES = 2000000

INITIAL_RANGE = 1024 * 1024


SCALAR_TYPES = {
    0: "<B",
    1: "<b",
    2: "<H",
    3: "<h",
    4: "<I",
    5: "<i",
    6: "<f",
    7: "<?",
    10: "<Q",
    11: "<q",
    12: "<d",
}


class IncompleteMetadata(Exception):
    pass


class GGUFReader:

    def __init__(self, data):

        self.data = memoryview(data)
        self.offset = 0

    def take(self, size):

        if size < 0:
            raise ValueError("Invalid metadata size")

        end = self.offset + size

        if end > len(self.data):
            raise IncompleteMetadata()

        result = self.data[self.offset:end]

        self.offset = end

        return result

    def scalar(self, fmt):

        return struct.unpack(
            fmt,
            self.take(struct.calcsize(fmt)),
        )[0]

    def string(self, keep=True):

        length = self.scalar("<Q")

        if length > MAX_METADATA_BYTES:
            raise ValueError("GGUF string exceeds limit")

        raw = self.take(length)

        if keep:
            return bytes(raw).decode("utf-8")

        return None

    def value(self, kind, keep=True):

        if kind in SCALAR_TYPES:

            value = self.scalar(SCALAR_TYPES[kind])

            return value if keep else None

        if kind == 8:

            return self.string(keep)

        if kind == 9:

            subtype = self.scalar("<I")
            count = self.scalar("<Q")

            if count > MAX_ARRAY_ENTRIES:
                raise ValueError("GGUF array exceeds limit")

            if subtype == 9:
                raise ValueError("Nested arrays unsupported")

            if not keep and subtype in SCALAR_TYPES:

                self.take(
                    count *
                    struct.calcsize(SCALAR_TYPES[subtype])
                )

                return None

            if keep and count > 4096:

                raise ValueError(
                    "Selected metadata array exceeds limit"
                )

            values = [] if keep else None

            for _ in range(count):

                value = self.value(subtype, keep)

                if keep:
                    values.append(value)

            return values

        raise ValueError(
            f"Unsupported GGUF metadata type: {kind}"
        )

    def parse(self):

        if bytes(self.take(4)) != b"GGUF":
            raise ValueError("Invalid GGUF magic")

        version = self.scalar("<I")

        if version != 3:
            raise ValueError("Unsupported GGUF version")

        tensor_count = self.scalar("<Q")
        metadata_count = self.scalar("<Q")

        if not 0 < metadata_count <= MAX_METADATA_ENTRIES:
            raise ValueError("Invalid metadata count")

        if not 0 < tensor_count <= 10000000:
            raise ValueError("Invalid tensor count")

        selected = {}
        seen = set()

        suffixes = (
            ".block_count",
            ".context_length",
            ".embedding_length",
            ".attention.head_count",
            ".attention.head_count_kv",
            ".attention.key_length",
            ".attention.value_length",
            ".attention.sliding_window",
            ".attention.sliding_window_pattern",
            ".attention.kv_lora_rank",
            ".attention.q_lora_rank",
        )

        general_keys = {
            "general.architecture",
            "general.file_type",
            "general.quantization_version",
            "general.alignment",
        }

        for _ in range(metadata_count):

            key = self.string()

            if key in seen:
                raise ValueError("Duplicate metadata key")

            seen.add(key)

            kind = self.scalar("<I")

            keep = (
                key in general_keys
                or key.endswith(suffixes)
                or ".ssm." in key
            )

            value = self.value(kind, keep)

            if keep:
                selected[key] = value

        return {
            "gguf_version": version,
            "tensor_count": tensor_count,
            "metadata_count": metadata_count,
            "metadata_bytes": self.offset,
            "metadata": selected,
        }


def download_prefix(url, size, artifact_size):

    size = min(size, artifact_size)

    request = urllib.request.Request(
        url,
        headers={
            "Range": f"bytes=0-{size-1}",
            "Accept-Encoding": "identity",
            "User-Agent": "AICluster-GGUF-Profiler/1",
        },
    )

    with urllib.request.urlopen(
        request,
        timeout=60,
    ) as response:

        if response.status != 206:

            raise RuntimeError(
                "Server did not honor HTTP range"
            )

        content_range = response.headers.get(
            "Content-Range", ""
        )

        match = re.fullmatch(
            r"bytes 0-(\d+)/(\d+)",
            content_range,
        )

        if not match:

            raise RuntimeError(
                "Invalid Content-Range"
            )

        end, total = map(int, match.groups())

        if total != artifact_size or end != size - 1:

            raise RuntimeError(
                "Artifact range or size mismatch"
            )

        data = response.read(size + 1)

        if len(data) != size:

            raise RuntimeError(
                "Unexpected HTTP response length"
            )

        return data


def fetch_metadata(model):

    artifact = next(
        item for item in model["files"]
        if item["filename"] == model["entry_file"]
    )

    repository = quote(
        model["repository"],
        safe="/",
    )

    revision = quote(
        model["revision"],
        safe="",
    )

    filename = quote(
        artifact["filename"],
        safe="",
    )

    url = (
        f"https://huggingface.co/{repository}"
        f"/resolve/{revision}/{filename}"
    )

    size = INITIAL_RANGE

    while size <= MAX_METADATA_BYTES:

        print(
            f"Reading GGUF prefix: "
            f"{size // 1024} KiB",
            flush=True,
        )

        data = download_prefix(
            url,
            size,
            artifact["size"],
        )

        try:

            result = GGUFReader(data).parse()

            result.update({
                "model_id": model["id"],
                "repository": model["repository"],
                "revision": model["revision"],
                "artifact_sha256": artifact["sha256"],
                "artifact_bytes": artifact["size"],
                "full_artifact_verified": False,
            })

            return result

        except IncompleteMetadata:

            if len(data) == artifact["size"]:
                raise ValueError("Truncated GGUF metadata")

            size *= 2

    raise ValueError(
        "Metadata exceeds configured download limit"
    )


def attention_geometry(metadata):

    arch = metadata["general.architecture"]

    prefix = arch + "."

    # Geometry alone does not prove that the
    # architecture uses a uniform full KV cache.

    if any(
        key.startswith(prefix + "ssm.")
        for key in metadata
    ):

        return {
            "supported": False,
            "reason": "State-space metadata present",
        }

    for field in (
        "attention.sliding_window",
        "attention.sliding_window_pattern",
        "attention.kv_lora_rank",
    ):

        if metadata.get(prefix + field):

            return {
                "supported": False,
                "reason": "Specialized attention metadata",
            }

    layers = metadata.get(prefix + "block_count")

    embedding = metadata.get(
        prefix + "embedding_length"
    )

    heads = metadata.get(
        prefix + "attention.head_count"
    )

    kv_heads = metadata.get(
        prefix + "attention.head_count_kv",
        heads,
    )

    geometry = (
        layers, embedding, heads, kv_heads,
    )

    if any(
        type(value) is not int
        or not 0 < value <= 65536
        for value in geometry
    ):

        return {
            "supported": False,
            "reason": "Non-uniform or missing geometry",
        }

    key_length = metadata.get(
        prefix + "attention.key_length"
    )

    value_length = metadata.get(
        prefix + "attention.value_length"
    )

    if key_length is None or value_length is None:

        if embedding % heads:

            return {
                "supported": False,
                "reason": "Ambiguous head dimensions",
            }

        default_length = embedding // heads

        if key_length is None:
            key_length = default_length

        if value_length is None:
            value_length = default_length

    if (
        type(key_length) is not int
        or type(value_length) is not int
        or not 0 < key_length <= 65536
        or not 0 < value_length <= 65536
        or kv_heads > heads
        or heads % kv_heads
    ):

        return {
            "supported": False,
            "reason": "Invalid attention dimensions",
        }

    kv = layers * kv_heads * (
        key_length * 2 +
        value_length * 2
    )

    if kv > 64 * 1024 * 1024:
        raise ValueError("KV estimate exceeds limit")

    return {
        "supported": True,
        "provisional": True,
        "architecture": arch,
        "layers": layers,
        "embedding_length": embedding,
        "attention_heads": heads,
        "kv_heads": kv_heads,
        "key_length": key_length,
        "value_length": value_length,
        "cache_type_k": "f16",
        "cache_type_v": "f16",
        "kv_bytes_per_token": kv,
    }


def main():

    parser = argparse.ArgumentParser()

    parser.add_argument(
        "--catalog",
        required=True,
        type=Path,
    )

    parser.add_argument(
        "--output-dir",
        required=True,
        type=Path,
    )

    args = parser.parse_args()

    envelope = json.loads(
        args.catalog.read_text()
    )

    catalog = json.loads(
        base64.b64decode(
            envelope["payload"],
            validate=True,
        )
    )

    assert catalog["channel"] == "dev"
    assert catalog["kind"] == "model_catalog"

    args.output_dir.mkdir(
        parents=True,
        exist_ok=True,
    )

    for model in catalog["models"]:

        if not re.fullmatch(
            r"[a-z0-9][a-z0-9._-]{0,95}",
            model["id"],
        ):

            raise ValueError("Invalid model ID")

        print(
            "\n===== MODEL:",
            model["id"],
            "=====",
            flush=True,
        )

        result = fetch_metadata(model)

        metadata = result["metadata"]

        assert (
            metadata["general.architecture"]
            == model["architecture"]
        )

        result["attention_geometry"] = (
            attention_geometry(metadata)
        )

        output = args.output_dir / (
            model["id"] + ".metadata.json"
        )

        with output.open("x") as file:

            json.dump(
                result,
                file,
                indent=2,
            )

        print(
            json.dumps(result, indent=2),
            flush=True,
        )


if __name__ == "__main__":
    main()
