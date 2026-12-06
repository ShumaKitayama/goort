#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "${ROOT_DIR}"

echo "=== GOort v0.1-P0e-1 Revision 2 Verification ==="
echo "Date: $(date -u +%Y-%m-%dT%H:%M:%SZ)"
echo "Audit Reference Commit (P0e-1): $(git rev-parse v0.1-p0e1-baseline^{commit} 2>/dev/null || echo 'missing')"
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
  GOWORK=off go test -short -count=1 ./...
)
echo

echo "--- [3] Race Detector (-race -count=1 across all 3 modules) ---"
GOWORK=off go test -race -count=1 ./...
(cd adapters/otel && GOWORK=off go test -race -count=1 ./...)
(cd tools && GOWORK=off go test -short -race -count=1 ./...)
echo

echo "--- [4] All 10 Fuzz Targets (3s each) ---"
GOWORK=off go test -fuzz=FuzzStrictJSONBody -fuzztime=3s .
GOWORK=off go test -fuzz=FuzzSensitiveDecode -fuzztime=3s .
(
  cd tools
  GOWORK=off go test -fuzz=FuzzValidateIDs -fuzztime=3s ./internal/contracts
  GOWORK=off go test -fuzz=FuzzCheckNoDuplicateJSONKeys -fuzztime=3s ./internal/contracts
  GOWORK=off go test -fuzz=FuzzDiffSnapshotSets -fuzztime=3s ./internal/contracts
  GOWORK=off go test -fuzz=FuzzPolicyDecode -fuzztime=3s ./internal/policy
  GOWORK=off go test -fuzz=FuzzPolicyEvaluate -fuzztime=3s ./internal/policy
  GOWORK=off go test -fuzz=FuzzParseApprovalBlock -fuzztime=3s ./internal/gate
  GOWORK=off go test -fuzz=FuzzParseProtectedContext -fuzztime=3s ./internal/gate
  GOWORK=off go test -fuzz=FuzzApprovalSubjectDigest -fuzztime=3s ./internal/gate
)
echo

echo "--- [5] Isolated Single-Package Performance Measurements (no -race, no parallel package contention) ---"
GOWORK=off go test -run='^$' -bench='Benchmark(Health|CreateOrder)$' -benchmem -count=1 .
(
  cd tools
  GOWORK=off go test -v -count=1 ./internal/policy -run TestP0d2_StandaloneP95Evidence
  GOWORK=off go test -v -count=1 ./internal/gate -run TestP0d3_PerformanceTargets
  GOWORK=off go test -v -count=1 ./internal/agc -run TestRev2_IncrementalPackageDiscoveryP95
)
echo

echo "--- [6] P0e-2 Handover & Trust Tier 1 Status ---"
echo "Trust Tier 1: NOT VERIFIED (P0e-2 A06-A12 Trust Boundary Hardening pending; GitHub Rulesets/Branch Protection unverified)."
echo
echo "=== ALL P0e-1 REVISION 2 VERIFICATION CHECKS PASSED ==="
