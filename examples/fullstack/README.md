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
- Node.js 26.12.0 and npm 11.20.0 for the verified frontend and SDK workflow. The standalone API needs Go alone.
- Chrome 158.0.8127.109 for browser verification. Set `GOORT_CHROME_BIN` to the path of the provisioned binary. The verifier checks the version and uses a temporary profile.
- Python 3 and oasdiff v1.42.0 for the complete regression suite.

## 1. Standalone Go Backend (No Node Required)

```bash
cd examples/fullstack/backend
GOWORK=off go test -mod=readonly -race -count=1 ./...
GOWORK=off go run -mod=readonly ./cmd/server --addr=127.0.0.1:8080 --auth-mode=bearer
```

- `--addr` defaults to `127.0.0.1:8080` (override with `GOORT_BACKEND_ADDR`). The server accepts loopback Host values and the explicitly configured listener host. Use a specific address if you opt into a non-loopback bind with `--allow-non-loopback`.
- `--auth-mode` selects `bearer` (default) or `cookie`.
- Stop cleanly with `Ctrl+C` (`SIGINT`/`SIGTERM`).

## 2. Build `goort` CLI and Regenerate / Check Contracts

From a clean checkout, provision the locked generator outside the analyzed source tree and build the CLI from the repository root:

```bash
export GOORT_SDKGEN_DIR="$(mktemp -d)/sdkgen"
cp -R tools/sdkgen "$GOORT_SDKGEN_DIR"
(cd "$GOORT_SDKGEN_DIR" && npm ci --ignore-scripts)
export GOWORK=off
export PATH="$(go env GOROOT)/bin:$PATH"
(cd tools && go build -mod=readonly -o "$GOORT_SDKGEN_DIR/goort" ./cmd/goort)
goort_cli="$GOORT_SDKGEN_DIR/goort"
backend=examples/fullstack/backend
example=examples/fullstack

"$goort_cli" snapshot --write --dir="$backend"
for profile in bearer cookie; do
  profile_flags=("--entrypoint=tasks-$profile-api" "--auth-scheme=$profile")
  if [ "$profile" = cookie ]; then
    profile_flags+=(--auth-cookie-name=goort_session)
  fi
  "$goort_cli" gen openapi --dir="$backend" "${profile_flags[@]}" --out="$example/contracts/openapi-$profile.json"
  "$goort_cli" gen sdk --dir="$backend" "${profile_flags[@]}" --out="$example/frontend/src/gen/sdk-$profile"
  "$goort_cli" gen openapi --check --dir="$backend" "${profile_flags[@]}" --out="$example/contracts/openapi-$profile.json"
  "$goort_cli" gen sdk --check --dir="$backend" "${profile_flags[@]}" --out="$example/frontend/src/gen/sdk-$profile"
done
"$goort_cli" snapshot --check --dir="$backend"
```

For a read-only check, run the commands that include `--check` with the same profile flags. Review the generated diff after intentional contract changes.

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

Open `http://127.0.0.1:5173/?profile=bearer` (or `?profile=cookie`). Match the URL profile to the backend's `--auth-mode`.

1. Select **Public Health** to confirm the Vite proxy can reach the API.
2. Enter the writer token for `tenant-alpha`. In Cookie mode, select **Cookie Login** to establish the fixture session. Then select **Auth WhoAmI** to confirm the identity.
3. Use **List Tasks** or **Create Task** with `tenant-alpha`. To see a permission failure, use the reader fixture and try to create a task in the same tenant. In Cookie mode, sign in with the reader first.

Stop both terminals with Ctrl+C before switching profiles. If a port is occupied, change the backend `--addr` and `GOORT_BACKEND_URL` together, or change `VITE_PORT` and open the corresponding browser URL. Vite exits on a port collision.

Fixture tokens (enter at runtime in the UI; never bundled into `dist/`):
- `fixture-token-alpha-writer` (`tenant-alpha`: `tasks:read`, `tasks:write`)
- `fixture-token-alpha-reader` (`tenant-alpha`: `tasks:read` only)
- `fixture-token-beta-writer` (`tenant-beta`: `tasks:read`, `tasks:write`)

## 4. Unified Verification (`goort verify`)

```bash
"$goort_cli" verify --fast --format=json --dir=examples/fullstack/backend
"$goort_cli" verify --full --sequential --format=json \
  --dir=examples/fullstack/backend \
  --entrypoint=tasks-bearer-api \
  --auth-scheme=bearer \
  --contracts=examples/fullstack/backend/.goort/contracts \
  --openapi=examples/fullstack/contracts/openapi-bearer.json \
  --sdk-dir=examples/fullstack/frontend/src/gen/sdk-bearer \
  --require-stage=snapshot_check,openapi_drift,sdk_drift,typescript_typecheck,go_build_vet_test
```

These commands use the CLI and generator provisioned in [step 2](#2-build-goort-cli-and-regenerate--check-contracts). A local `PASS` applies to the stages that ran. The browser suite runs separately. See [stage statuses](../../docs/cli/reference.md#verify-a-checkout).

Run `./scripts/verify_p1b2a.sh` from a disposable checkout for the baseline regressions, standalone API smoke test, build, drift checks, and both browser profiles. Export `GOORT_OASDIFF_BIN` and the independently verified `GOORT_OASDIFF_SHA256` for the provisioned oasdiff binary.

## 5. Limitations

- `examples/fullstack/backend/go.mod` uses an example-local `replace github.com/ShumaKitayama/goort => ../../..` until distribution (#26) is completed.
- Use the same loopback origin for the UI and its `/api` requests. Cookie mode uses a host-only HttpOnly, SameSite=Lax fixture cookie over local HTTP. It omits the `Secure` attribute so the fixture works over HTTP. Use a disposable browser profile for the fixture session.
- `goort verify` runs at Trust Tier 0 locally and does not establish production security.
