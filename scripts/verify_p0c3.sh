#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

echo "=== GOort v0.1-P0c-3 Verification ==="
echo "Date: $(date -u '+%Y-%m-%dT%H:%M:%SZ')"
echo "Commit: $(git rev-parse HEAD)"
echo "Go: $(go version)"
echo "OS/Arch: $(uname -s)/$(uname -m)"
echo "GOMAXPROCS: $(go env GOMAXPROCS)"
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

echo "--- [5] Build CLI binaries and run E2E sanity check ---"
TMP_BIN="$(mktemp -d)"
trap 'rm -rf "$TMP_BIN"' EXIT
(
  cd tools
  GOWORK=off go build -o "$TMP_BIN/goort" ./cmd/goort
  GOWORK=off go build -o "$TMP_BIN/goort-vet" ./cmd/goort-vet
)
"$TMP_BIN/goort" version --format=json
"$TMP_BIN/goort" explain --all --format=json > /dev/null
"$TMP_BIN/goort" check --dir=tools/testdata/smallapp --no-cache --format=json
echo ""

echo "=== ALL P0c-3 VERIFICATION CHECKS PASSED ==="
