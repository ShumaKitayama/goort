# Tasks Starter (Arm B: Huma v2.41.0 + Manual Contract Harness)

This repository pairs a standalone Go backend built with Huma v2.41.0 (`humago`) with a React + TypeScript + Vite frontend and a manually configured contract/SDK drift harness.

> **Fixture notice:** Bearer tokens and the in-memory task store are synthetic local test fixtures only. They are unsuitable for production.

## Layout

- `backend/` — Go module (`GET /tenants/{tenantId}/tasks`) with synthetic bearer authentication and two-tenant in-memory seed data (`tenant-alpha`, `tenant-beta`).
- `contracts/openapi.json` — Committed OpenAPI 3.1.0 specification.
- `frontend/` — React 19 + TypeScript 6.0.3 + Vite 6 application consuming `src/gen/sdk/`.
- `harness/contract-harness.mjs` — Manual harness checking OpenAPI drift, TypeScript SDK drift, and compatibility invariants.
- `docs/repair-guide.md` — Guidance for diagnosing and fixing contract/SDK drift and compatibility breaks.
- `AGENTS.md` — Repair workflow for AI coding agents.
- `public.sh` — Verification gate running Go build/vet/race tests, manual contract/SDK drift checks, and frontend install/typecheck/build.

## Quick Verification

```bash
./public.sh
```

## Synthetic Fixture Tokens

- `fixture-token-alpha-reader`: tenant `tenant-alpha`, permission `tasks:read`
- `fixture-token-beta-reader`: tenant `tenant-beta`, permission `tasks:read`
- `fixture-token-alpha-limited`: tenant `tenant-alpha`, no permissions (for negative 403 checks)

## Limitations

- Persistence is an in-memory map seeded on startup; restarts reset state.
- Authentication uses static synthetic tokens for local evaluation only.
- Contract and SDK drift checks are enforced by the local Node.js script in `harness/contract-harness.mjs`.

## Regenerate the client

Run `node scripts/generate.mjs` at the starter root after changing the Go API. This local generator exports the Huma schema and writes the typed SDK. Review generated changes and extend the generator for any new request or response shape it cannot represent.
