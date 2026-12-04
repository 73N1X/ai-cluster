# Public source scope

Inferion is distributed under Apache-2.0 for its
original project source. Third-party licensing
obligations remain applicable.

This snapshot consolidates independent development
branches over the existing public repository history.
It does not reproduce the private operational history.

## Included

- Go Master and Worker source
- Shared inference and control protocols
- IPC and hardware telemetry infrastructure
- Model and runtime catalog support
- Experimental distributed compute and inference logic
- Selected Desktop, Launcher, Installer and Web source

## Excluded

- Private deployment configuration and credentials
- Databases, runtime logs and operational history
- Generated binaries, models and dependency directories
- Deployment-specific installer manifests
- Local aliases and private toolchain installations
- Generated Windows resource objects
- Workflows pending public execution review
- Selected placeholder assets

## Build status

The source publication gate builds the Linux Master
and Windows AMD64 Worker. Desktop, Web, Launcher and
Installer require separate build and integration validation.

Publication does not activate a deployment or grant access
to an existing Inferion service.

See CONTRIBUTING.md, SECURITY.md and
THIRD_PARTY_NOTICES.md for additional requirements.
