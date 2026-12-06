#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

echo "=== GOort v0.1-P0d-1 Verification ==="
echo "Date: $(date -u '+%Y-%m-%dT%H:%M:%SZ')"
echo "Commit: $(git rev-parse HEAD)"
echo "Go: $(go version)"
echo "OS/Arch: $(uname -s)/$(uname -m)"
echo ""

echo "--- [1] Root module zero external dependencies check ---"
MODS="$(GOWORK=off go list -m all)"
echo "$MODS"
if [ "$MODS" != "github.com/ShumaKitayama/goort" ]; then
  echo "FAIL: root module has unexpected dependencies"
  exit 1
fi
echo "PASS: root module has zero external dependencies"
echo ""

echo "--- [2] Build, vet, and uncached race tests: root ---"
GOWORK=off go build ./...
GOWORK=off go vet ./...
GOWORK=off go test -race -count=1 ./...
echo ""

echo "--- [3] Build, vet, and uncached race tests: adapters/otel ---"
(cd adapters/otel && GOWORK=off go build ./... && GOWORK=off go vet ./... && GOWORK=off go test -race -count=1 ./...)
echo ""

echo "--- [4] Build, vet, and uncached race tests: tools (all packages) ---"
(cd tools && GOWORK=off go build ./... && GOWORK=off go vet ./... && GOWORK=off go test -race -count=1 ./...)
echo ""

echo "--- [5] Fuzz tests (3s each) ---"
(cd tools && GOWORK=off go test -fuzz=FuzzValidateIDs -fuzztime=3s ./internal/contracts)
(cd tools && GOWORK=off go test -fuzz=FuzzCheckNoDuplicateJSONKeys -fuzztime=3s ./internal/contracts)
(cd tools && GOWORK=off go test -fuzz=FuzzDiffSnapshotSets -fuzztime=3s ./internal/contracts)
echo ""

echo "--- [6] Benchmarks ---"
(cd tools && GOWORK=off go test -run=^$ -bench=. -benchmem -benchtime=100x ./internal/contracts)
echo ""

echo "=== ALL P0d-1 VERIFICATION CHECKS PASSED ==="
