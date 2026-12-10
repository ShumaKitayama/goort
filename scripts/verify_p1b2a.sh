#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd -P)"
cd "${ROOT_DIR}"

OASDIFF_BIN="${GOORT_OASDIFF_BIN:-/tmp/goort-p1a2-tools/oasdiff}"
export GOORT_OASDIFF_BIN="${OASDIFF_BIN}"
export GOORT_OASDIFF_SHA256="${GOORT_OASDIFF_SHA256:-$(shasum -a 256 "${OASDIFF_BIN}" | awk '{print $1}')}"

SDKGEN_DIR="${GOORT_SDKGEN_DIR:-/tmp/goort-p1a4-tools}"
export GOORT_SDKGEN_DIR="${SDKGEN_DIR}"

BROWSER_OUT="${GOORT_P1B2A_BROWSER_OUT:-${ROOT_DIR}/docs/evidence/p1b2a/browser-results.json}"
DRIFT_OUT="${GOORT_P1B2A_DRIFT_OUT:-${ROOT_DIR}/docs/evidence/p1b2a/drift-results.json}"

cleanup_frontend_artifacts() {
  rm -rf "${ROOT_DIR}/examples/fullstack/frontend/node_modules" \
         "${ROOT_DIR}/examples/fullstack/frontend/dist" \
         "${ROOT_DIR}/examples/fullstack/backend/.goort/cache"
}
trap cleanup_frontend_artifacts EXIT
cleanup_frontend_artifacts

echo "=== [1/6] P1b-1 baseline suite (DEV-06) ==="
./scripts/verify_p1b1.sh

echo "=== [2/6] Standalone Go backend build/vet/race WITHOUT Node on PATH (DEV-01b) ==="
GO_BIN_DIR="$(dirname "$(command -v go)")"
(
  cd "${ROOT_DIR}/examples/fullstack/backend"
  PATH="${GO_BIN_DIR}:/usr/bin:/bin" GOWORK=off go build -mod=readonly ./...
  PATH="${GO_BIN_DIR}:/usr/bin:/bin" GOWORK=off go vet -mod=readonly ./...
  PATH="${GO_BIN_DIR}:/usr/bin:/bin" GOWORK=off go test -mod=readonly -race -count=1 ./...
)
mods="$(GOWORK=off go list -m all)"
if [ "${mods}" != "github.com/ShumaKitayama/goort" ]; then
  echo "ERROR: root module has unexpected dependencies: ${mods}"
  exit 1
fi

echo "=== [3/6] Frontend clean install, strict typecheck, and Vite production build (DEV-04a) ==="
(
  cd "${ROOT_DIR}/examples/fullstack/frontend"
  npm ci --ignore-scripts
  npm run typecheck
  npm run build
)

echo "=== [4/6] Drift, breaking consumer detection, and goort verify Fast/Full (DEV-04a..c) ==="
node "${ROOT_DIR}/examples/fullstack/e2e/drift_and_verify.mjs" --out "${DRIFT_OUT}"

echo "=== [5/6] Real headless Chrome E2E across Bearer, Cookie, CSRF, and secrets (DEV-01..05) ==="
node "${ROOT_DIR}/examples/fullstack/e2e/browser_e2e.mjs" --out "${BROWSER_OUT}"

echo "=== [6/6] README path and flag verification (DEV-07) ==="
for p in \
  "examples/fullstack/README.md" \
  "examples/fullstack/backend/go.mod" \
  "examples/fullstack/backend/cmd/server/main.go" \
  "examples/fullstack/contracts/openapi-bearer.json" \
  "examples/fullstack/contracts/openapi-cookie.json" \
  "examples/fullstack/frontend/package.json" \
  "examples/fullstack/frontend/package-lock.json" \
  "examples/fullstack/frontend/vite.config.ts" \
  "examples/fullstack/frontend/src/gen/sdk-bearer/index.ts" \
  "examples/fullstack/frontend/src/gen/sdk-cookie/index.ts"; do
  if [ ! -f "${ROOT_DIR}/${p}" ]; then
    echo "ERROR: missing README-referenced file: ${p}"
    exit 1
  fi
done
echo "verify_p1b2a.sh: ALL CHECKS PASSED"
