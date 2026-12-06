#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

echo "=== GOort v0.1-P0a Independent Verification ==="
echo "Timestamp: $(date -u +%Y-%m-%dT%H:%M:%SZ)"
echo "Git HEAD: $(git rev-parse HEAD)"
echo "Git Status:"
git status -s
echo "OS/Arch: $(uname -a)"
echo "CPU: $(sysctl -n machdep.cpu.brand_string 2>/dev/null || nproc)"
echo "Go Version: $(go version)"
echo "Go Env: GOOS=$(go env GOOS) GOARCH=$(go env GOARCH) GOVERSION=$(go env GOVERSION) GOTOOLCHAIN=$(go env GOTOOLCHAIN)"

echo ""
echo "=== 1. Runtime Module Dependency Check (Zero External Deps) ==="
RUNTIME_MODS="$(GOWORK=off go list -m all)"
echo "$RUNTIME_MODS"
if [ "$(echo "$RUNTIME_MODS" | wc -l | tr -d ' ')" -ne 1 ] || [ "$RUNTIME_MODS" != "github.com/ShumaKitayama/goort" ]; then
  echo "ERROR: Runtime module must have zero external dependencies!"
  exit 1
fi

echo ""
echo "=== 2. Root Module Build & Vet (GOWORK=off) ==="
GOWORK=off go build ./...
GOWORK=off go vet ./...

echo ""
echo "=== 3. Root Module Tests with Race Detector (GOWORK=off) ==="
GOWORK=off go test -v -race ./...

echo ""
echo "=== 4. Tools Module Build, Vet & Schema Parity Tests (GOWORK=off) ==="
(
  cd "$ROOT_DIR/tools"
  GOWORK=off go build ./...
  GOWORK=off go vet ./...
  GOWORK=off go test -v -race ./...
)

echo ""
echo "=== 5. Performance Benchmarks (10 iterations, GOWORK=off) ==="
GOWORK=off go test -run='^$' -bench=. -benchmem -count=10 -benchtime=1s ./...

echo ""
echo "=== VERIFICATION COMPLETE: ALL CHECKS PASSED ==="
