#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "${ROOT_DIR}"

echo "=== GOort v0.1-P0d-3 Verification ==="
echo "Date: $(date -u +%Y-%m-%dT%H:%M:%SZ)"
echo "Baseline Tag (P0d-2): $(git rev-parse v0.1-p0d2-baseline^{commit} 2>/dev/null || echo 'missing')"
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

echo "--- [2] P0d-2 Baseline Regression (verify_p0d2.sh) ---"
./scripts/verify_p0d2.sh
echo

echo "--- [3] P0d-3 Gate & CLI Race Tests ---"
(
  cd tools
  GOWORK=off go build ./...
  GOWORK=off go vet ./...
  GOWORK=off go test -v -race -count=1 ./internal/gate
  GOWORK=off go test -v -race -count=1 ./internal/cli -run TestCLI_GateE2EAndForbiddenFlags
)
echo

echo "--- [4] P0d-3 Gate Fuzz Tests (3s each) ---"
(
  cd tools
  GOWORK=off go test -fuzz=FuzzParseApprovalBlock -fuzztime=3s ./internal/gate
  GOWORK=off go test -fuzz=FuzzParseProtectedContext -fuzztime=3s ./internal/gate
  GOWORK=off go test -fuzz=FuzzApprovalSubjectDigest -fuzztime=3s ./internal/gate
)
echo

echo "--- [5] P0d-2 Audit & P0d-3 Performance Benchmarks (100 warm Nearest-Rank p95) ---"
(
  cd tools
  GOWORK=off go test -v -count=1 ./internal/policy -run TestP0d2_StandaloneP95Evidence
  GOWORK=off go test -v -count=1 ./internal/gate -run TestP0d3_PerformanceTargets
)
echo

echo "--- [6] Trust Tier 1 Live GitHub Protection Note ---"
echo "Trust Tier 1: NOT VERIFIED in local verification run (GitHub Rulesets/Branch Protection require live repository verification)."
echo
echo "=== ALL P0d-3 LOCAL VERIFICATION CHECKS PASSED ==="
