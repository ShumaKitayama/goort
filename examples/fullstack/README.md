# GOort Fullstack Example (`examples/fullstack`)

This example pairs a standalone Go backend (`examples/fullstack/backend`) with a React + TypeScript + Vite frontend (`examples/fullstack/frontend`). The Go code is the single source of truth for OpenAPI 3.1.1 specs, the generated TypeScript SDK, and Valibot runtime validation.

> **Fixture notice:** Authentication, user tokens, and the in-memory task store are synthetic local fixtures only. They are not suitable for production.

## Directory Layout

- `backend/` — Standalone Go module (`tasks` domain: `/api/health`, `/api/me`, `/api/tenants/{tenantId}/tasks`).
- `contracts/` — Committed OpenAPI 3.1.1 specs (`openapi-bearer.json`, `openapi-cookie.json`).
- `frontend/` — React 19 + TypeScript 6.0.3 + Vite 6 app consuming generated SDKs in `src/gen/sdk-bearer` and `src/gen/sdk-cookie`.
- `e2e/` — Automated drift/verification (`drift_and_verify.mjs`) and headless Chrome CDP E2E (`browser_e2e.mjs`).

## Prerequisites

- Go 1.27.4+
- Node.js 20+ and npm (optional if running only the Go backend)
- Pinned `sdkgen` toolchain directory (`GOORT_SDKGEN_DIR=/tmp/goort-p1a4-tools`, installed with `npm ci --ignore-scripts` from `tools/sdkgen`)
- Pinned `oasdiff` v1.42.0 (`GOORT_OASDIFF_BIN=/tmp/goort-p1a2-tools/oasdiff`) when running full compatibility checks

## 1. Standalone Go Backend (No Node Required)

```bash
cd examples/fullstack/backend
GOWORK=off go test -mod=readonly -race -count=1 ./...
GOWORK=off go run -mod=readonly ./cmd/server --addr=127.0.0.1:8080 --auth-mode=bearer
```

- `--addr` defaults to `127.0.0.1:8080` (override with `GOORT_BACKEND_ADDR`). Non-loopback binds are refused unless `--allow-non-loopback` is passed.
- `--auth-mode` selects `bearer` (default) or `cookie`.
- Stop cleanly with `Ctrl+C` (`SIGINT`/`SIGTERM`).

## 2. Build `goort` CLI and Regenerate / Check Contracts

From the repository root:

```bash
cd tools && GOWORK=off go build -mod=readonly -o /tmp/goort ./cmd/goort && cd ..

GOWORK=off /tmp/goort snapshot --check --dir=examples/fullstack/backend
GOWORK=off GOORT_SDKGEN_DIR=/tmp/goort-p1a4-tools /tmp/goort gen openapi --check --dir=examples/fullstack/backend --entrypoint=tasks-bearer-api --auth-scheme=bearer --out=examples/fullstack/contracts/openapi-bearer.json
GOWORK=off GOORT_SDKGEN_DIR=/tmp/goort-p1a4-tools /tmp/goort gen openapi --check --dir=examples/fullstack/backend --entrypoint=tasks-cookie-api --auth-scheme=cookie --auth-cookie-name=goort_session --out=examples/fullstack/contracts/openapi-cookie.json
GOWORK=off GOORT_SDKGEN_DIR=/tmp/goort-p1a4-tools /tmp/goort gen sdk --check --dir=examples/fullstack/backend --entrypoint=tasks-bearer-api --auth-scheme=bearer --out=examples/fullstack/frontend/src/gen/sdk-bearer
GOWORK=off GOORT_SDKGEN_DIR=/tmp/goort-p1a4-tools /tmp/goort gen sdk --check --dir=examples/fullstack/backend --entrypoint=tasks-cookie-api --auth-scheme=cookie --auth-cookie-name=goort_session --out=examples/fullstack/frontend/src/gen/sdk-cookie
```

To regenerate after intentional Go contract changes, drop `--check` (and run `snapshot --write` when updating snapshots).

## 3. Frontend Setup & Same-Origin Local Development

```bash
cd examples/fullstack/frontend
npm ci --ignore-scripts
npm run typecheck
npm run build
```

Start the backend and Vite dev server in two terminals (same-origin `/api` proxy, `changeOrigin: false`):

```bash
# Terminal 1 (bearer profile; use --auth-mode=cookie for cookie profile)
cd examples/fullstack/backend
GOWORK=off go run -mod=readonly ./cmd/server --addr=127.0.0.1:8080 --auth-mode=bearer

# Terminal 2
cd examples/fullstack/frontend
GOORT_BACKEND_URL=http://127.0.0.1:8080 VITE_PORT=5173 npm run dev
```

Open `http://127.0.0.1:5173/?profile=bearer` (or `?profile=cookie`).

Fixture tokens (enter at runtime in the UI; never bundled into `dist/`):
- `fixture-token-alpha-writer` (`tenant-alpha`: `tasks:read`, `tasks:write`)
- `fixture-token-alpha-reader` (`tenant-alpha`: `tasks:read` only)
- `fixture-token-beta-writer` (`tenant-beta`: `tasks:read`, `tasks:write`)

## 4. Unified Verification (`goort verify`)

```bash
GOWORK=off /tmp/goort verify --fast --format=json --dir=examples/fullstack/backend
GOWORK=off GOORT_SDKGEN_DIR=/tmp/goort-p1a4-tools /tmp/goort verify --full --sequential --format=json \
  --dir=examples/fullstack/backend \
  --entrypoint=tasks-bearer-api \
  --auth-scheme=bearer \
  --contracts=examples/fullstack/backend/.goort/contracts \
  --openapi=examples/fullstack/contracts/openapi-bearer.json \
  --sdk-dir=examples/fullstack/frontend/src/gen/sdk-bearer \
  --require-stage=snapshot_check,openapi_drift,sdk_drift,typescript_typecheck,go_build_vet_test
```

## 5. Limitations

- `examples/fullstack/backend/go.mod` uses an example-local `replace github.com/ShumaKitayama/goort => ../../..` until distribution (#26) is completed.
- Cookie mode runs over local HTTP without the `Secure` attribute and uses a fixture-only `/api/session/login` endpoint; both are unsuitable for production.
- `goort verify` runs at Trust Tier 0 locally and does not establish production security.
