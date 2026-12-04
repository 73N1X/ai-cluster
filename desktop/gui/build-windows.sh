#!/usr/bin/env bash
set -Eeuo pipefail
umask 077
export PATH="/opt/ai-cluster/toolchain/go/bin:$PATH"
export GOWORK=off GIT_PAGER=cat GOMAXPROCS=2
trap 'echo "[FAIL] Line $LINENO: $BASH_COMMAND" >&2' ERR
cd -- "$(dirname -- "${BASH_SOURCE[0]}")"
ROOT="$(cd ../.. && pwd)"
echo '===== DESKTOP-01 BUILD ====='
test "$ROOT" = /opt/ai-cluster
test "$(git -C "$ROOT" branch --show-current)" = feat/desktop-ipc-foundation
test -f "$ROOT/ipc/key_windows.go"
test -f "$ROOT/worker/ipc_start_windows.go"
command -v node >/dev/null || { echo '[FAIL] Node.js is missing; install Node.js 22 LTS first.'; exit 1; }
command -v npm >/dev/null || { echo '[FAIL] npm is missing'; exit 1; }
node -e 'const [a,b]=process.versions.node.split(".").map(Number);if(a<22||(a===22&&b<12)){console.error("Node 22.12 or newer required");process.exit(1)}'
node --version; npm --version; go version
sha256sum "$ROOT/go.mod" "$ROOT/go.sum" > /tmp/inferion-desktop01-parent-mod.sha256
echo '===== BUILD EMBEDDED FRONTEND ====='
(
 cd frontend
 if [ ! -f package-lock.json ]; then npm install --package-lock-only --ignore-scripts --no-audit --no-fund; fi
 npm ci --no-audit --no-fund
 npm run build
 test -s dist/index.html
)
echo '===== EMBED WINDOWS ICON RESOURCE ====='
(
 export GOOS=linux GOARCH=amd64 CGO_ENABLED=0
 go run github.com/akavel/rsrc@v0.10.2 -arch amd64 -ico assets/app-icon.ico -o app_icon_windows_amd64.syso
)
test -s app_icon_windows_amd64.syso
echo '===== WINDOWS AMD64 BUILD ====='
BUILD_DIR="$(mktemp -d /opt/inferion-desktop01-build.XXXXXX)"
(
 export GOOS=windows GOARCH=amd64 CGO_ENABLED=0
 go mod tidy
 go build -mod=readonly -p 2 -trimpath -ldflags='-s -w -H=windowsgui' -o "$BUILD_DIR/InferionDesktop.exe" .
)
echo '===== CHECK PARENT MODULE ====='
sha256sum -c /tmp/inferion-desktop01-parent-mod.sha256
file "$BUILD_DIR/InferionDesktop.exe"
sha256sum "$BUILD_DIR/InferionDesktop.exe"
echo "Desktop artifact: $BUILD_DIR/InferionDesktop.exe"
echo '===== DESKTOP-01 COMPLETE (UNPUBLISHED) ====='
