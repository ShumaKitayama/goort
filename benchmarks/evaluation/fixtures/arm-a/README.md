# Tasks Starter (Arm A: Huma v2.41.0)

This repository contains a standalone Go backend built with Huma v2.41.0 (`humago`) and a React + TypeScript + Vite frontend using a typed Valibot-validated SDK.

> **Fixture notice:** Bearer tokens and the in-memory task store are synthetic local test fixtures only. They are unsuitable for production.

## Layout

- `backend/` — Go module (`GET /tenants/{tenantId}/tasks`) with synthetic bearer authentication and two-tenant in-memory seed data (`tenant-alpha`, `tenant-beta`).
- `contracts/openapi.json` — OpenAPI 3.1.0 specification matching the backend API.
- `frontend/` — React 19 + TypeScript 6.0.3 + Vite 6 application consuming `src/gen/sdk/`.
- `public.sh` — Verification script running Go build/vet/race tests and frontend install/typecheck/build.

## Quick Verification

```bash
./public.sh
```

## Synthetic Fixture Tokens

- `fixture-token-alpha-reader`: tenant `tenant-alpha`, permission `tasks:read`
- `fixture-token-beta-reader`: tenant `tenant-beta`, permission `tasks:read`
- `fixture-token-alpha-limited`: tenant `tenant-alpha`, no permissions (for negative 403 checks)

## Local Development

```bash
# Terminal 1: Go backend (loopback only by default)
cd backend
GOWORK=off go run -mod=readonly ./cmd/server --addr=127.0.0.1:8080

# Terminal 2: Vite dev server (proxies /tenants to GOORT_BACKEND_URL)
cd frontend
npm ci --ignore-scripts
GOORT_BACKEND_URL=http://127.0.0.1:8080 npm run dev
```

## Limitations

- Persistence is an in-memory map seeded on startup; restarts reset state.
- Authentication uses static synthetic tokens for local evaluation only.

## Regenerate the client

Run `node scripts/generate.mjs` at the starter root after changing the Go API. This local generator exports the Huma schema and writes the typed SDK. Review generated changes and extend the generator for any new request or response shape it cannot represent.
