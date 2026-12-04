<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="brand/svg/logo-dark-background.svg">
  <img src="brand/svg/logo-light-background.svg" alt="Inferion" width="420">
</picture>

# INFERION

### Distributed Intelligence Infrastructure

**Independent nodes. Collective intelligence.**

A GPU-powered inference platform that connects independent computing resources to a unified, OpenAI-compatible API — built for AI applications, developer tools, and autonomous coding agents.

![License](https://img.shields.io/badge/license-Apache--2.0-blue?style=flat-square)
![Stage](https://img.shields.io/badge/stage-development-6366f1?style=flat-square)
![Milestone](https://img.shields.io/badge/milestone-v0.8.6--dev-2563eb?style=flat-square)
![Go](https://img.shields.io/badge/core-Go-00ADD8?style=flat-square&logo=go&logoColor=white)
![CUDA](https://img.shields.io/badge/backend-CUDA-76B900?style=flat-square&logo=nvidia&logoColor=white)
![Vulkan](https://img.shields.io/badge/backend-Vulkan-A41E22?style=flat-square&logo=vulkan&logoColor=white)
![API](https://img.shields.io/badge/API-OpenAI%20compatible-334155?style=flat-square)

[Architecture](#architecture) · [Capabilities](#capabilities) · [API](#api) · [Coding agents](#coding-agent-integration) · [Development](#development) · [Roadmap](#roadmap) · [Brand identity](brand/README.md)

</div>

---

## What is Inferion?

Inferion is a distributed AI inference platform designed to turn independently operated GPUs into a coordinated compute network.

Rather than requiring every application to manage model downloads, GPU placement, runtime compatibility, and remote execution, Inferion separates these responsibilities into a centralized control plane and a distributed execution plane. Applications communicate with a single API; the platform selects eligible resources and coordinates inference on remote workers.

The project is built around three principles:

- **Compute where resources exist.** Execute inference on eligible contributor hardware rather than requiring a GPU on the central server.
- **One interface, multiple resources.** Abstract model placement, hardware selection, and runtime management behind a consistent API.
- **Operational control by design.** Use authenticated workers, signed artifacts, explicit capabilities, resource reservations, and bounded execution.

Inferion is not a model, a training framework, or a replacement for llama.cpp. It is the orchestration and execution infrastructure that connects models, hardware, and applications.

> **Development milestone:** End-to-end integration with Kilo Code in Visual Studio Code has been demonstrated on a remote NVIDIA RTX 5070 Ti using Qwen3-4B-Instruct-2507 in Q4_K_M quantization. The agent created and read files, executed unit tests, diagnosed an intentionally introduced bug, repaired the implementation, and verified the fix.

## Architecture

> **Source availability:** The public branch contains a consolidated development snapshot. Some documented milestones, deployment tools and independently built components may require additional integration or validation.

```mermaid
flowchart TB
    subgraph Clients[Application layer]
        A[AI applications and SDKs]
        B[VS Code / Kilo Code]
    end
    subgraph Core[Inferion Core - control plane]
        C[OpenAI-compatible API]
        D[Authentication and admission]
        E[Capability-aware scheduler]
        F[(SQLite state)]
        G[Signed model and runtime catalogs]
        H[Telemetry and resource reservations]
        C --> D --> E
        E <--> F
        E <--> H
        G --> E
    end
    subgraph Network[Authenticated worker network]
        I[Inferion Worker A]
        J[Inferion Worker B]
        K[Inferion Worker N]
    end
    A --> C
    B --> C
    E -->|HTTPS job delivery| I
    E -->|HTTPS job delivery| J
    E -->|HTTPS job delivery| K
    I --> L[llama.cpp / NVIDIA CUDA]
    J --> M[llama.cpp / Vulkan]
    K --> N[Compatible GPU resources]
    I -.->|Control and inference events| C
    J -.->|Control and inference events| C
    K -.->|Control and inference events| C
```

### Control plane

The Core (currently implemented in `master/`) handles API authentication, model discovery, inference admission, hardware-aware scheduling, job lifecycle management, and persistent state. It can operate without a local inference GPU.

### Execution plane

Windows AMD64 workers discover hardware, report capabilities and available resources, install authorized runtimes and models, execute assigned jobs, and return inference results. Runtime processes can remain resident for reuse where appropriate.

### Communication plane

Authenticated HTTPS carries worker heartbeats, job assignments, and job results. WebSocket control channels carry real-time notifications, cancellation, and incremental inference events. The API exposes streaming responses using Server-Sent Events (SSE). Private networking based on Tailscale supports the project's peer-to-peer compute paths.

### Request lifecycle

```mermaid
sequenceDiagram
    participant Client as Application / Coding Agent
    participant Core as Inferion Core
    participant Worker as Remote Worker
    participant GPU as llama.cpp / GPU
    Client->>Core: Chat completion request
    Core->>Core: Authenticate, validate, select model and GPU
    Worker->>Core: Authenticated heartbeat
    Core-->>Worker: Assigned inference job
    Worker->>GPU: Execute inference
    GPU-->>Worker: Generated text / tool calls
    Worker-->>Core: Incremental inference events
    Core-->>Client: SSE completion deltas
    Worker-->>Core: Final job result
    Core-->>Client: Final completion / stream termination
    opt Client-side tool execution
        Client->>Client: Execute authorized tool locally
        Client->>Core: Submit tool result in conversation history
    end
```

## Capabilities

| Area | Implemented capabilities |
| --- | --- |
| Inference | Remote GGUF inference through llama.cpp; NVIDIA CUDA and Vulkan execution paths |
| Scheduling | Automatic GPU selection, model and runtime compatibility, resource reservations, memory-aware placement, capability-aware admission |
| Model lifecycle | Signed catalogs, automatic multi-model provisioning, verified downloads, local registry and historical catalog compatibility |
| Runtime lifecycle | Signed runtime catalogs, artifact verification, runtime provisioning, health checks and recovery |
| API | Model discovery, chat completions, bearer authentication, streaming and non-streaming responses, usage reporting |
| Agent support | Native function/tool calling, tool-call history, text content parts, extended tool definitions, incremental tool-call streaming |
| Execution lifecycle | Persistent inference engines, cancellation, bounded job execution, durable job state and worker journals |
| Networking | Authenticated heartbeats, real-time WebSocket control, private networking and throughput measurement |
| Updates | Signed Windows worker releases, monotonic release sequences, verified installation and rollback handling |
| Observability | Hardware identity, GPU memory, engine residency, performance telemetry and sanitized request diagnostics |

### Distributed execution modes

Inferion includes single-GPU remote scheduling, local multi-GPU sharding, and cross-node distributed CUDA inference code paths. Cross-node CUDA inference was validated at an earlier development milestone. These modes have different compatibility and resource requirements; the coding-agent milestone uses single-GPU remote execution, not cross-node model sharding.

Distributed execution is not equivalent to decentralized consensus: Inferion currently uses a centralized control plane to coordinate distributed resources.

## API

Inferion implements a focused subset of the OpenAI Chat Completions API, allowing compatible clients to use the platform without implementing its internal worker protocol.

| Method | Path relative to the configured API base | Purpose |
| --- | --- | --- |
| `GET` | `/models` | Discover authorized model identifiers |
| `POST` | `/chat/completions` | Generate chat completions, including supported tools and streaming |

The examples below assume an authorized API credential and a reachable development deployment. Replace the illustrative host with the endpoint supplied by your operator. Do not commit credentials to the repository.

```bash
export INFERION_BASE_URL="https://your-inferion-host/dev/v1"
read -rsp "Inferion API key: " INFERION_API_KEY
export INFERION_API_KEY
printf '\n'
```

### Discover models

```bash
curl --fail-with-body --silent --show-error \
  "$INFERION_BASE_URL/models" \
  -H "Authorization: Bearer $INFERION_API_KEY"
```

### Generate a completion

```bash
curl --fail-with-body --silent --show-error \
  "$INFERION_BASE_URL/chat/completions" \
  -H "Authorization: Bearer $INFERION_API_KEY" \
  -H 'Content-Type: application/json' \
  -d '{
    "model": "qwen3-4b-instruct-2507-q4_k_m",
    "messages": [{"role": "user", "content": "Explain GPU inference in one paragraph."}],
    "temperature": 0.2,
    "max_tokens": 256,
    "stream": false
  }'
```

### Python integration

Use the OpenAI Python SDK with a custom base URL:

```python
import os
from openai import OpenAI

client = OpenAI(
    base_url=os.environ["INFERION_BASE_URL"],
    api_key=os.environ["INFERION_API_KEY"],
)

stream = client.chat.completions.create(
    model="qwen3-4b-instruct-2507-q4_k_m",
    messages=[{"role": "user", "content": "Write a Python factorial function."}],
    max_tokens=512,
    stream=True,
)

for chunk in stream:
    if chunk.choices:
        print(chunk.choices[0].delta.content or "", end="", flush=True)
```

This is an example of the supported API shape, not a claim that every OpenAI SDK version or feature has been tested.

### Native function calling

```json
{
  "model": "qwen3-4b-instruct-2507-q4_k_m",
  "messages": [
    {"role": "user", "content": "Use the calculator tool to add 12 and 30."}
  ],
  "tools": [
    {
      "type": "function",
      "function": {
        "name": "add",
        "description": "Add two numbers.",
        "parameters": {
          "type": "object",
          "properties": {
            "a": {"type": "number"},
            "b": {"type": "number"}
          },
          "required": ["a", "b"]
        }
      }
    }
  ],
  "tool_choice": "auto",
  "parallel_tool_calls": false,
  "max_tokens": 512,
  "stream": false
}
```

The model proposes a structured tool call; the application validates and executes the tool under its own permissions, then supplies the corresponding result in conversation history. Inferion transports tool calls — it does not execute arbitrary application tools on the contributor's computer.

### Current request limits

| Limit | Development configuration |
| --- | ---: |
| Model context ceiling | 32,768 tokens |
| Maximum generation | 4,096 tokens |
| Tool definitions per request | 64 |
| Description per tool (extended workers) | 32 KiB |
| JSON schema per tool | 32 KiB |
| Serialized tool definitions (extended workers) | 256 KiB |
| Structured input (extended workers) | 256 KiB |
| HTTP request body | 1 MiB |

Byte limits are not token budgets. Input must still fit the selected model's context together with generation and template overhead. Requests exceeding legacy tool limits require a worker advertising the extended-input capability.

Unsupported features include multimodal inputs, arbitrary sampling parameters, strict tool schemas, and named tool selection objects. This is not a complete implementation of the OpenAI API; clients must use the supported subset.

## Coding agent integration

The v0.8.6-dev milestone was validated using Kilo Code in Visual Studio Code with remote Qwen3 inference.

| End-to-end scenario | Observed outcome |
| --- | --- |
| Create a Python calculator and read it back | Completed |
| Generate unit tests and run them in the Windows terminal | 4 tests passed |
| Diagnose an intentionally broken multiplication function | Failure detected |
| Repair the implementation without changing the tests | Completed |
| Run the same tests after the repair | 4 tests passed |

The agent used its local file and terminal tools; the model ran on a remote GPU. This validates the basic agent loop — not general coding accuracy, production reliability, or parity with frontier coding models.

### Kilo Code provider example

For the validated client setup, configure a custom OpenAI-compatible provider with the following model limits. Merge this provider into your existing configuration instead of replacing unrelated settings. Set the API key through an environment variable visible to the VS Code process.

```jsonc
{
  "provider": {
    "inferion": {
      "name": "Inferion",
      "npm": "@ai-sdk/openai-compatible",
      "options": {
        "baseURL": "https://your-inferion-host/dev/v1",
        "apiKey": "{env:INFERION_API_KEY}"
      },
      "models": {
        "qwen3-4b-instruct-2507-q4_k_m": {
          "name": "Qwen3 4B Instruct - Inferion",
          "tool_call": true,
          "reasoning": false,
          "limit": {
            "context": 32768,
            "output": 4096
          }
        }
      }
    }
  }
}
```

The provider identifier and endpoint above are examples. The demonstrated deployment used the legacy provider identifier `ai-cluster`. Start with a disposable workspace and review the agent's local tool permissions before allowing file or terminal operations.

## Model inventory

The development catalog contains two authorized GGUF models:

| Model | Quantization | Configured context | Status |
| --- | --- | ---: | --- |
| Qwen3-4B-Instruct-2507 | Q4_K_M | 32,768 | Chat, native tool calling and coding-agent workflow validated |
| Qwen2.5-Coder-7B-Instruct | Q4_K_M | See active catalog | Authorized; native tool calling has known limitations in the tested configuration |

Catalog membership does not guarantee that a compatible worker is online or that the model is currently resident. Model and runtime artifacts are managed separately from the source repository and retain their upstream licensing terms.

## Security and trust model

Inferion is designed for a controlled network of enrolled contributors, rather than unrestricted execution on anonymous hosts.

| Mechanism | Purpose |
| --- | --- |
| One-time worker invitations | Controlled enrollment |
| Authenticated worker credentials | Worker identity and request authorization |
| API bearer credentials | Access control at the application interface |
| Signed catalogs and updates | Artifact authenticity and release integrity |
| SHA-256 artifact verification | Detect corrupted or altered downloads |
| Capability-aware dispatch | Avoid incompatible assignments |
| Resource reservations and maintenance gates | Coordinate GPU execution, provisioning and updates |
| Request and output validation | Bound accepted structures and generated data |
| Sanitized diagnostics | Inspect compatibility failures without logging raw API keys or full prompts in these diagnostics |

**Trust boundary:** workers necessarily process inference inputs, which may contain conversation history, source code, and tool definitions. Transport encryption and signed binaries do not protect plaintext inputs from the execution host or its operator. Use trusted workers, avoid sending secrets, and do not treat the current platform as confidential computing or a hardened multi-tenant isolation environment.

Signing keys, API secrets, private configuration, databases, and binary/model artifacts must remain outside version control. Security review and production hardening are ongoing.

## Repository structure

```text
.
├── master/                 # Control plane, API, scheduler and state
├── worker/                 # Worker, GPU execution and lifecycle management
├── protocol/               # Shared types, capabilities and validation
├── internal/
│   ├── modelcatalog/       # Signed model catalog support
│   ├── runtimecatalog/     # Signed runtime catalog support
│   └── trust/              # Public trust material
├── runtimes/               # Runtime integration and experimental patches
├── scripts/                # Build, publication, monitoring and test utilities
├── tools/                  # Supporting command-line utilities
└── .github/workflows/      # CI and runtime build workflows
```

The Inferion brand is being introduced incrementally. Existing Go module paths, worker storage identifiers, cryptographic signature domains, and deployment identifiers retain their original `ai-cluster` / `AICluster` values for compatibility.

## Development

The codebase is primarily Go, with Python tooling for artifact publication, operational monitoring and integration tests. The control plane uses SQLite; workers use llama.cpp for model execution. See `go.mod` for the required Go toolchain version.

From the repository root:

```bash
go test ./... -count=1
go test -race ./... -count=1
go vet ./...
git diff --check
```

Build the control plane:

```bash
mkdir -p bin
go build -trimpath -o bin/cluster-master-v0.8.6-dev ./master
```

A Windows AMD64 development build can be produced with the repository's release builder. The script expects the managed Go toolchain at `toolchain/go/bin/go` and embeds the release version, channel, sequence and deployment origin:

```bash
python3 scripts/build_worker.py 0.8.3-dev --sequence 38 --channel dev
```

The sequence above identifies the existing milestone; do not reuse it to publish a different binary. Building a worker does not enroll it or publish an update. Deployment requires operator-provided configuration, signed catalogs, enrollment credentials and authorized artifacts. A standalone installation guide is not yet included.

### Signed catalog integration test

General tests do not require private deployment artifacts. To exercise the optional historical catalog transition test, provide the corresponding signed fixtures:

```bash
AI_CLUSTER_TEST_CATALOG_HISTORY=/path/to/catalog-history \
AI_CLUSTER_TEST_CATALOG_V2=/path/to/catalog-v2.signed.json \
go test ./master -run '^TestSignedModelCatalogTransition$' -v -count=1
```

The milestone passed local regression tests, Go's race detector, static analysis and the signed catalog transition integration test. This is a record of the milestone's validation, not a live CI status indicator.

## Release milestone

| Component | Version |
| --- | --- |
| Git tag | [`v0.8.6-dev`](https://github.com/73N1X/ai-cluster/tree/v0.8.6-dev) |
| Milestone commit | [`d187364`](https://github.com/73N1X/ai-cluster/commit/d187364) |
| Control plane | `0.8.6-dev` |
| Windows worker | `0.8.3-dev` |
| Worker release sequence | `38` |
| Model catalog sequence | `2` |
| Validated coding-agent runtime | llama.cpp b12674 / CUDA 13.5 |
| Validated coding-agent hardware | NVIDIA RTX 5070 Ti |

Development releases and source tags are distinct from public production releases. This milestone is maintained on the development branch; it does not imply a generally available service.

## Roadmap

| Priority | Direction |
| --- | --- |
| P0 | Consolidate documentation, identity and deployment procedures |
| P1 | Optimize prompt prefill and KV-cache/prefix reuse |
| P2 | Improve TTFT, throughput and end-to-end latency measurement |
| P3 | Evaluate larger contexts and more capable coding models |
| P4 | Validate concurrent users, scheduling fairness and load balancing |
| P5 | Expand the operator console and resource visibility |
| P6 | Develop user-level quotas, access management and resource accounting |
| P7 | Harden security, operational recovery and private beta readiness |

Roadmap items are planned work, not shipped features or delivery commitments.

## Technology

Inferion builds on [Go](https://go.dev/), [llama.cpp](https://github.com/ggml-org/llama.cpp), [Qwen](https://github.com/QwenLM), [SQLite](https://sqlite.org/), [Tailscale](https://tailscale.com/), NVIDIA CUDA and Vulkan. Coding-agent validation uses [Kilo Code](https://github.com/Kilo-Org/kilocode). These are upstream projects and technologies, not project sponsorships or partnerships.

## Project status and licensing

Inferion is under active development. Original project code in this repository is licensed under the [Apache License, Version 2.0](LICENSE). Third-party components, runtime artifacts and model weights remain subject to their respective licenses and notices; see [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md). Contributions are welcome under the guidelines in [CONTRIBUTING.md](CONTRIBUTING.md). Report vulnerabilities privately as described in [SECURITY.md](SECURITY.md). Source availability does not grant access to a hosted deployment or its credentials.

---

<div align="center">

**INFERION**

*Independent nodes. Collective intelligence.*

</div>


## Public development snapshot

The public source includes the Go control plane,
Worker, shared protocol, IPC, hardware telemetry,
model/runtime catalog infrastructure, distributed
execution development, and selected Desktop,
Launcher, Installer and Web source components.

This is a development snapshot, not a production
binary release. Experimental functionality is not
represented as universally supported or production-ready.

See [PUBLIC_SOURCE.md](PUBLIC_SOURCE.md) for
publication scope and build limitations.
