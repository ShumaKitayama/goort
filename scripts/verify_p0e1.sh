#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "${ROOT_DIR}"

echo "=== GOort v0.1-P0e-1 Verification ==="
echo "Date: $(date -u +%Y-%m-%dT%H:%M:%SZ)"
echo "Baseline Tag (P0d-3): $(git rev-parse v0.1-p0d3-baseline^{commit} 2>/dev/null || echo 'missing')"
echo "Current Commit: $(git rev-parse HEAD)"
echo "Current Tree: $(git rev-parse HEAD^{tree})"
echo "Go: $(go version)"
echo "OS/Arch: $(uname -s)/$(uname -m)"
echo "Git Status (short):"
git status -s || true
echo

echo "--- [1] Root module zero external dependencies check ---"
ROOT_MODS="$(GOWORK=off go list -m all)"
echo "${ROOT_MODS}"
if [[ "${ROOT_MODS}" != "github.com/ShumaKitayama/goort" ]]; then
  echo "FAIL: root module has unexpected external dependencies"
  exit 1
fi
echo "PASS: root module has zero external dependencies"
echo

echo "--- [2] Build, vet, and functional tests (all 3 modules, including real loopback HTTP wire contract) ---"
GOWORK=off go build ./...
GOWORK=off go vet ./...
GOWORK=off go test -v -count=1 -run TestWireContract_RealLoopbackHTTP .
GOWORK=off go test -count=1 ./...
(
  cd adapters/otel
  GOWORK=off go build ./...
  GOWORK=off go vet ./...
  GOWORK=off go test -count=1 ./...
)
(
  cd tools
  GOWORK=off go build ./...
  GOWORK=off go vet ./...
  GOWORK=off go test -count=1 ./...
)
echo

echo "--- [3] Race Detector (-race -count=1 across all 3 modules) ---"
GOWORK=off go test -race -count=1 ./...
(cd adapters/otel && GOWORK=off go test -race -count=1 ./...)
(cd tools && GOWORK=off go test -race -count=1 ./...)
echo

echo "--- [4] Fuzz Testing (3s each) ---"
(
  cd tools
  GOWORK=off go test -fuzz=FuzzPolicyDecode -fuzztime=3s ./internal/policy
  GOWORK=off go test -fuzz=FuzzPolicyEvaluate -fuzztime=3s ./internal/policy
  GOWORK=off go test -fuzz=FuzzParseApprovalBlock -fuzztime=3s ./internal/gate
  GOWORK=off go test -fuzz=FuzzParseProtectedContext -fuzztime=3s ./internal/gate
  GOWORK=off go test -fuzz=FuzzApprovalSubjectDigest -fuzztime=3s ./internal/gate
)
echo

echo "--- [5] Isolated Single-Package Performance Measurements (no -race, no parallel package contention) ---"
(
  cd tools
  GOWORK=off go test -v -count=1 ./internal/policy -run TestP0d2_StandaloneP95Evidence
  GOWORK=off go test -v -count=1 ./internal/gate -run TestP0d3_PerformanceTargets
)
echo

echo "--- [6] Trust Tier 1 & P0e-2 Status Note ---"
echo "Trust Tier 1: NOT VERIFIED (live GitHub Rulesets/Branch Protection unverified; P0e-2 Trust Boundary Hardening pending)."
echo
echo "=== ALL P0e-1 VERIFICATION CHECKS PASSED ==="
