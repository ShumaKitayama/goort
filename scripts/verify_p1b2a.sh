#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd -P)"
cd "${ROOT_DIR}"

# Full verification uses GOTOOLCHAIN=local for child processes.
export PATH="$(go env GOROOT)/bin:${PATH}"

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
  work="$(mktemp -d)"
  ln -s "${GO_BIN_DIR}/go" "${work}/go"
  export PATH="${work}:/usr/bin:/bin"
  export GOWORK=off
  server_pid=
  trap 'if [ -n "${server_pid}" ]; then kill "${server_pid}" 2>/dev/null || true; wait "${server_pid}" 2>/dev/null || true; fi; rm -rf "${work}"' EXIT
  if command -v node || command -v npm; then
    echo "ERROR: Node or npm is on the standalone test PATH"
    exit 1
  fi
  set -x
  go build -mod=readonly ./...
  go vet -mod=readonly ./...
  go test -mod=readonly -race -count=1 -v ./...
  go build -mod=readonly -o "${work}/server" ./cmd/server
  "${work}/server" --addr=127.0.0.1:0 --auth-mode=bearer >"${work}/server.log" 2>&1 &
  server_pid=$!
  for _ in {1..100}; do
    addr="$(sed -n 's/.*listening on http:\/\/\(127\.0\.0\.1:[0-9]*\) .*/\1/p' "${work}/server.log")"
    [ -z "${addr}" ] || break
    kill -0 "${server_pid}"
    sleep 0.1
  done
  test -n "${addr}"
  curl --fail --silent --show-error "http://${addr}/api/health"
  host_status="$(curl --silent --show-error --output /dev/null --write-out '%{http_code}' \
    --header 'Host: fixture-untrusted.example.test' "http://${addr}/api/health")"
  test "${host_status}" = 421
  if "${work}/server" --addr="${addr}" >"${work}/collision.log" 2>&1; then
    echo "ERROR: backend started on an occupied port"
    exit 1
  fi
  grep -i 'address already in use' "${work}/collision.log"
  if "${work}/server" --addr=0.0.0.0:0 >"${work}/nonloopback.log" 2>&1; then
    echo "ERROR: backend accepted a non-loopback address"
    exit 1
  fi
  grep 'refusing non-loopback' "${work}/nonloopback.log"
  kill -TERM "${server_pid}"
  wait "${server_pid}"
  server_pid=
  if curl --fail --silent --connect-timeout 1 "http://${addr}/api/health"; then
    echo "ERROR: backend still listening after SIGTERM"
    exit 1
  fi
)
mods="$(GOWORK=off go list -m all)"
if [ "${mods}" != "github.com/ShumaKitayama/goort" ]; then
  echo "ERROR: root module has unexpected dependencies: ${mods}"
  exit 1
fi

echo "=== [3/6] Frontend clean install, strict typecheck, and Vite production build (DEV-04a) ==="
(
  cd "${ROOT_DIR}/examples/fullstack/frontend"
  set -x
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
