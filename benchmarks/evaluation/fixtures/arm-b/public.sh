#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)"
export PATH="$(go env GOROOT)/bin:${PATH}"
export GOWORK=off

echo "=== [Arm B] Go build, vet, and HTTP tests (-race) ==="
(
  cd "${ROOT_DIR}/backend"
  go build -mod=readonly ./...
  go vet -mod=readonly ./...
  go test -mod=readonly -race -count=1 ./...
)

echo "=== [Arm B] Manual contract, SDK drift, and compatibility gate ==="
(
  cd "${ROOT_DIR}"
  node ./harness/contract-harness.mjs --check
)

echo "=== [Arm B] Frontend install, typecheck, and production build ==="
(
  cd "${ROOT_DIR}/frontend"
  npm ci --ignore-scripts
  npm run typecheck
  npm run build
)

echo "Arm B public verification: PASS"
