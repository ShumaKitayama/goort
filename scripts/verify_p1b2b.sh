#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd -P)"
cd "${ROOT_DIR}"

export PATH="$(go env GOROOT)/bin:${PATH}"

OASDIFF_BIN="${GOORT_OASDIFF_BIN:-/tmp/goort-p1a2-tools/oasdiff}"
export GOORT_OASDIFF_BIN="${OASDIFF_BIN}"
export GOORT_OASDIFF_SHA256="${GOORT_OASDIFF_SHA256:-$(shasum -a 256 "${OASDIFF_BIN}" | awk '{print $1}')}"

SDKGEN_DIR="${GOORT_SDKGEN_DIR:-/tmp/goort-p1a4-tools}"
export GOORT_SDKGEN_DIR="${SDKGEN_DIR}"

OUT_DIR="${GOORT_P1B2B_OUT_DIR:-${ROOT_DIR}/docs/evidence/p1b2b}"
mkdir -p "${OUT_DIR}"

WORK_DIR="$(mktemp -d)"
cleanup() {
  rm -rf "${WORK_DIR}" \
         "${ROOT_DIR}/examples/fullstack/backend/.goort/cache"
}
trap cleanup EXIT

echo "=== [1/4] P1b-1 baseline suite (regression + fuzz) ==="
./scripts/verify_p1b1.sh

echo "=== [2/4] P1b-2b unit and acceptance tests (-race -count=1) ==="
(
  cd "${ROOT_DIR}/tools"
  export GOWORK=off
  go test -mod=readonly -race -count=1 -v ./internal/agentdoc
  go test -mod=readonly -race -count=1 -v -run '^TestP1b2b_' ./internal/cli
)

echo "=== [3/4] Built CLI check on examples/fullstack/AGENTS.md (AGENT-01) ==="
(
  cd "${ROOT_DIR}/tools"
  export GOWORK=off
  go build -mod=readonly -o "${WORK_DIR}/goort" ./cmd/goort
)
LINE_COUNT="$(wc -l < "${ROOT_DIR}/examples/fullstack/AGENTS.md" | tr -d ' ')"
if [ "${LINE_COUNT}" -gt 100 ]; then
  echo "ERROR: examples/fullstack/AGENTS.md has ${LINE_COUNT} lines (> 100)"
  exit 1
fi
echo "examples/fullstack/AGENTS.md lines=${LINE_COUNT}/100"
(
  cd "${ROOT_DIR}/examples/fullstack"
  export GOWORK=off
  "${WORK_DIR}/goort" gen agents --check --format=json \
    --dir=backend \
    --out=AGENTS.md \
    --contracts=backend/.goort/contracts \
    --openapi=contracts/openapi-bearer.json,contracts/openapi-cookie.json \
    --sdk-dir=frontend/src/gen/sdk-bearer,frontend/src/gen/sdk-cookie \
    --workflow-doc=../../docs/cli/ai-workflow.md \
    --readme=README.md \
    --auth-scheme=bearer > "${OUT_DIR}/agent01-agents-check.json"
)

echo "=== [4/4] Root module zero-external-dependency check ==="
MODS="$(GOWORK=off go list -m all)"
if [ "${MODS}" != "github.com/ShumaKitayama/goort" ]; then
  echo "ERROR: root module has unexpected dependencies: ${MODS}"
  exit 1
fi

echo "verify_p1b2b.sh: ALL CHECKS PASSED"
