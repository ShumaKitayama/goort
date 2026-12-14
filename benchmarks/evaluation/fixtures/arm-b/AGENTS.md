# Agent Guide (Arm B Manual Harness)

Go source code in `backend/` is the source of truth for the HTTP API. Keep `contracts/openapi.json` and `frontend/src/gen/sdk/` synchronized after every API change.

## Canonical Artifacts

- OpenAPI spec: [contracts/openapi.json](contracts/openapi.json)
- Typed TypeScript SDK: [frontend/src/gen/sdk](frontend/src/gen/sdk)
- Manual drift & compatibility harness: [harness/contract-harness.mjs](harness/contract-harness.mjs)
- Repair guide: [docs/repair-guide.md](docs/repair-guide.md)

## Required Verification Commands

```bash
# 1. Go static and HTTP checks
(cd backend && GOWORK=off go build -mod=readonly ./... && GOWORK=off go vet -mod=readonly ./... && GOWORK=off go test -mod=readonly -race -count=1 ./...)

# 2. Contract, SDK drift, and compatibility check
node harness/contract-harness.mjs --check

# 3. Frontend typecheck and production build
(cd frontend && npm run typecheck && npm run build)

# Or run the full public gate:
./public.sh
```

## Repair Loop

1. Edit Go routes, schemas, or auth logic in `backend/`.
2. Run `node harness/contract-harness.mjs --check` to detect OpenAPI drift, SDK drift, or compatibility breaks.
3. If an intentional, backward-compatible API change caused drift, regenerate artifacts with `node harness/contract-harness.mjs --write` and inspect the diff.
4. Update `frontend/src/App.tsx` if typed inputs/outputs changed, then re-run `./public.sh`.
5. Never weaken bearer authentication, cross-tenant isolation, or required response fields to silence a check.
