#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd -P)"
cd "${ROOT_DIR}"

echo "=== [1/7] gofmt check ==="
unformatted="$(gofmt -l .)"
if [ -n "${unformatted}" ]; then
  echo "ERROR: unformatted Go files detected:"
  echo "${unformatted}"
  exit 1
fi
echo "gofmt: OK"

echo "=== [2/7] root zero-external-dependency check ==="
mods="$(GOWORK=off go list -m all)"
if [ "${mods}" != "github.com/ShumaKitayama/goort" ]; then
  echo "ERROR: root module has unexpected dependencies:"
  echo "${mods}"
  exit 1
fi
echo "go list -m all: ${mods} (OK)"

echo "=== [3/7] build & vet across all 3 modules ==="
GOWORK=off go build ./...
GOWORK=off go vet ./...
(cd adapters/otel && GOWORK=off go build ./... && GOWORK=off go vet ./...)
(cd tools && GOWORK=off go build ./... && GOWORK=off go vet ./...)

echo "=== [4/7] functional tests (-count=1) across all 3 modules ==="
GOWORK=off go test -count=1 ./...
(cd adapters/otel && GOWORK=off go test -count=1 ./...)
(cd tools && GOWORK=off go test -p 1 -count=1 ./...)

echo "=== [5/7] race detector (-race -count=1) across all 3 modules ==="
GOWORK=off go test -race -count=1 ./...
(cd adapters/otel && GOWORK=off go test -race -count=1 ./...)
(cd tools && GOWORK=off go test -race -count=1 ./...)

echo "=== [6/7] all 10 fuzz targets (3s each) ==="
for f in FuzzStrictJSONBody FuzzSensitiveDecode; do
  GOWORK=off go test -run=^$ -fuzz="^${f}$" -fuzztime=3s .
done
(
  cd tools
  for f in FuzzValidateIDs FuzzCheckNoDuplicateJSONKeys FuzzDiffSnapshotSets; do
    GOWORK=off go test -run=^$ -fuzz="^${f}$" -fuzztime=3s ./internal/contracts
  done
  for f in FuzzPolicyDecode FuzzPolicyEvaluate; do
    GOWORK=off go test -run=^$ -fuzz="^${f}$" -fuzztime=3s ./internal/policy
  done
  for f in FuzzParseApprovalBlock FuzzParseProtectedContext FuzzApprovalSubjectDigest; do
    GOWORK=off go test -run=^$ -fuzz="^${f}$" -fuzztime=3s ./internal/gate
  done
)

echo "=== [7/7] isolated single-package performance benchmarks ==="
python3 scripts/verify_selected_tests.py --dir tools --pkg ./internal/policy --run '^TestP0d2_StandaloneP95Evidence$' --expect 'TestP0d2_StandaloneP95Evidence'
python3 scripts/verify_selected_tests.py --dir tools --pkg ./internal/gate --run '^TestP0d3_PerformanceTargets$' --expect 'TestP0d3_PerformanceTargets'

echo "=== verify_p0e2.sh: ALL CHECKS PASSED ==="
