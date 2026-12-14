# Agent Guide (Arm C: GOort Integrated Harness)

Go source code in `backend/` is the single source of truth for routes, authorization boundaries, schemas, OpenAPI projections, and the TypeScript SDK.

## Canonical Artifacts

- Contract snapshots: [backend/.goort/contracts](backend/.goort/contracts)
- OpenAPI 3.1.1 projection: [contracts/openapi.json](contracts/openapi.json)
- Typed TypeScript SDK: [frontend/src/gen/sdk](frontend/src/gen/sdk)
- CLI binary: `./bin/goort` (or `GOORT_BIN` override)

## Entrypoints and Operations

- Entrypoint: `tasks-api`
- Operations: `tasks.list` (`GET /tenants/{tenantId}/tasks`, permission `tasks:read`)

## Repair Loop

1. Run `./bin/goort check --format=json --dir=backend` and inspect `diagnostics[].nextAction`.
2. Assess impact with `./bin/goort impact --target=operation:tasks.list --entrypoint=tasks-api --format=json --dir=backend` and inspect rule explanations with `./bin/goort explain <RULE_ID> --format=json`.
3. Edit Go code in `backend/`, then update snapshots and OpenAPI:
   ```bash
   ./bin/goort snapshot --write --dir=backend
   ./bin/goort gen openapi --dir=backend --entrypoint=tasks-api --auth-scheme=bearer --out=contracts/openapi.json
   ```
4. If `GOORT_SDKGEN_DIR` is provisioned, regenerate and check the SDK:
   ```bash
   ./bin/goort gen sdk --dir=backend --entrypoint=tasks-api --auth-scheme=bearer --out=frontend/src/gen/sdk
   ```
5. Re-run `./public.sh` before handoff.

## Boundaries

- Local CLI checks run at Trust Tier 0 and cannot self-approve policy or release gates.
- Do not bypass `backend/.goort/contracts` checks or weaken tenant authorization to pass tests.
