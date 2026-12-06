#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

echo "=== GOort v0.1-P0c-2 Verification ==="
echo "Date: $(date -u '+%Y-%m-%dT%H:%M:%SZ')"
echo "Commit: $(git rev-parse HEAD)"
echo "Go: $(go version)"
echo ""

echo "--- [1] Root module zero external dependencies check ---"
GOWORK=off go list -m all
MODS="$(GOWORK=off go list -m all)"
if [ "$MODS" != "github.com/ShumaKitayama/goort" ]; then
  echo "FAIL: root module has unexpected dependencies: $MODS"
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

echo "--- [4] Build, vet, and uncached race tests: tools ---"
(cd tools && GOWORK=off go build ./... && GOWORK=off go vet ./... && GOWORK=off go test -race -count=1 ./...)
echo ""

echo "--- [5] Loader parity & Incremental differential tests ---"
(cd tools && GOWORK=off go test -v -race -count=1 -run='TestLoaderCandidatesParity|TestIncremental' ./internal/agc)
echo ""

echo "--- [6] agcbench sanity check (Medium & Large) ---"
TMP_BENCH="$(mktemp)"
trap 'rm -f "$TMP_BENCH"' EXIT
(cd tools && GOWORK=off go build -o "$TMP_BENCH" ./cmd/agcbench)
"$TMP_BENCH" -dir tools/testdata/mediumapp -repo-root . -scenario no-change -iters 20
"$TMP_BENCH" -dir tools/testdata/largeapp -repo-root . -scenario no-change -iters 20
echo ""

echo "=== ALL P0c-2 VERIFICATION CHECKS PASSED ==="
