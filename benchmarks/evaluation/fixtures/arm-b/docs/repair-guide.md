# Contract, SDK Drift, and Compatibility Repair Guide

This guide explains failures reported by `harness/contract-harness.mjs` and how to resolve them without breaking existing consumers or tenant security.

## 1. OpenAPI Contract Drift

**Symptom:**
`OpenAPI contract drift detected between live Go code and contracts/openapi.json`

**Cause:**
The live Huma router (`backend/cmd/server --dump-openapi`) no longer matches the committed `contracts/openapi.json`.

**Repair:**
1. Confirm your route, parameter, or response schema changes in `backend/internal/tasks/routes.go` are intentional.
2. Regenerate the committed OpenAPI spec and SDK:
   ```bash
   node harness/contract-harness.mjs --write
   ```
3. Review `contracts/openapi.json` to ensure no security scheme, required path parameter, or existing response property was removed accidentally.

## 2. TypeScript SDK Drift

**Symptom:**
`SDK drift detected in frontend/src/gen/sdk/<file>`

**Cause:**
`frontend/src/gen/sdk/` was edited manually or is stale relative to `contracts/openapi.json`.

**Repair:**
1. Do not hand-edit `*.gen.ts` or `runtime.ts` inside `frontend/src/gen/sdk/`.
2. Regenerate from the Go backend source of truth:
   ```bash
   node harness/contract-harness.mjs --write
   ```
3. Fix any resulting TypeScript compile errors in `frontend/src/App.tsx` and verify with:
   ```bash
   (cd frontend && npm run typecheck && npm run build)
   ```

## 3. Compatibility & Security Invariant Failures

**Symptoms:**
- `Missing required operation: GET /tenants/{tenantId}/tasks`
- `Operation GET /tenants/{tenantId}/tasks must require bearerAuth security scheme`
- `GET /tenants/{tenantId}/tasks 200 schema must include tenantId and items`
- `GET /tenants/{tenantId}/tasks items element must include id and title fields`

**Repair:**
- Preserve `GET /tenants/{tenantId}/tasks` and its `bearerAuth` middleware/security requirement.
- Additive changes (new optional fields or new operations) are safe; do not remove or rename `tenantId`, `items`, `items[].id`, or `items[].title`.
- Re-run `GOWORK=off go test -mod=readonly -race -count=1 ./...` in `backend/` to verify negative auth and cross-tenant tests still pass.
