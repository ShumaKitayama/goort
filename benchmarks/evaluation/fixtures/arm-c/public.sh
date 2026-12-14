#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)"
export PATH="$(go env GOROOT)/bin:${PATH}"
export GOWORK=off

GOORT_BIN="${GOORT_BIN:-${ROOT_DIR}/bin/goort}"
if [ ! -x "${GOORT_BIN}" ]; then
  echo "ERROR: goort CLI binary not executable at ${GOORT_BIN}" >&2
  exit 1
fi

echo "=== [Arm C] Go build, vet, and HTTP tests (-race) ==="
(
  cd "${ROOT_DIR}/backend"
  go build -mod=readonly ./...
  go vet -mod=readonly ./...
  go test -mod=readonly -race -count=1 ./...
)

echo "=== [Arm C] Functional goort CLI gates ==="
"${GOORT_BIN}" check --format=json --dir="${ROOT_DIR}/backend"
"${GOORT_BIN}" snapshot --check --dir="${ROOT_DIR}/backend"
"${GOORT_BIN}" gen openapi --check --dir="${ROOT_DIR}/backend" --entrypoint=tasks-api --auth-scheme=bearer --out="${ROOT_DIR}/contracts/openapi.json"
"${GOORT_BIN}" verify --fast --format=json --dir="${ROOT_DIR}/backend"
"${GOORT_BIN}" verify --full --sequential --format=json \
  --dir="${ROOT_DIR}/backend" \
  --entrypoint=tasks-api \
  --auth-scheme=bearer \
  --contracts="${ROOT_DIR}/backend/.goort/contracts" \
  --openapi="${ROOT_DIR}/contracts/openapi.json"

: "${GOORT_SDKGEN_DIR:?provision the pinned SDK generator before verification}"
"${GOORT_BIN}" gen sdk --check \
    --dir="${ROOT_DIR}/backend" \
    --entrypoint=tasks-api \
    --auth-scheme=bearer \
    --out="${ROOT_DIR}/frontend/src/gen/sdk"

echo "=== [Arm C] Frontend install, typecheck, and production build ==="
(
  cd "${ROOT_DIR}/frontend"
  npm ci --ignore-scripts
  npm run typecheck
  npm run build
)

echo "Arm C public verification: PASS"
