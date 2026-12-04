# Inferion Desktop — Desktop-01

Windows x64 first integration. Derived from `project(2).zip`: original worker navigation, CSS palette, brand mark, metric cards and panel layout. The web project remains unchanged. The native component intentionally removes demo-only controls and fake values. No network listener or remote token is introduced.

Build on `/opt/ai-cluster` (IPC-04 source required), branch `feat/desktop-ipc-foundation`: `bash desktop/gui/build-windows.sh`. Requires Node.js 22.12+ and the existing Go toolchain. Wails v3.1.0 pinned; npm and Go lock files are generated on first build. Local environment did not have these dependencies: source syntax checked, full build pending. Windows WebView2 required.

The executable accepts `-master` and `-channel` matching the actual Worker exactly; defaults are DEV (`https://clusternode.prestapp.xyz/dev`, `dev`). It never starts, stops or updates the worker. Uses the IPC-04 DPAPI key and five authenticated read-only calls. Each snapshot uses a new bounded session; native Go polling retries after disconnection. Close hides window, tray click reopens, tray Exit quits only GUI. Current worker without IPC shows unavailable, as intended. Runtime UI and tray not yet physically verified.

Not implemented: enrollment, install/start/stop of Worker, resource limits, model provisioning, download progress, log streaming, historical jobs, desktop updater/installer, single-instance guard, Windows executable resources/code signing. No fabricated telemetry or actions. No source/manifest changes outside desktop/gui.
