# Agent Guide

Go source code in `backend` is the single source of truth.
Run the commands below from this directory with `goort` on `PATH`.

## Canonical Contracts and Docs

- [Contract snapshots](backend/.goort/contracts)
- [OpenAPI `openapi-bearer.json`](contracts/openapi-bearer.json)
- [OpenAPI `openapi-cookie.json`](contracts/openapi-cookie.json)
- [TypeScript SDK `sdk-bearer`](frontend/src/gen/sdk-bearer)
- [TypeScript SDK `sdk-cookie`](frontend/src/gen/sdk-cookie)
- [Example README](README.md)
- [AI repair workflow](../../docs/cli/ai-workflow.md)

## Entrypoints and Operations

- Entrypoints: `tasks-bearer-api`, `tasks-cookie-api`
- Operations: `tasks.create`, `tasks.health`, `tasks.list`, `tasks.whoami`

## Repair Loop

1. Check contracts and read `diagnostics[].nextAction` (`FIX`, `ESCALATE_TO_HUMAN`, `RETRY_ENVIRONMENT`, `NONE`).
2. Assess impact on shared types or operations, inspect rule details with `goort explain`, edit Go code, and regenerate.
3. Re-run `goort verify` and `goort gen agents --check` before handoff.

```sh
goort check --format=json --dir=backend
goort impact --target=operation:tasks.create --entrypoint=tasks-bearer-api --format=json --dir=backend
goort explain GOORT-AGC-001 --format=json
goort verify --fast --format=json --dir=backend
goort gen openapi --check --format=json --dir=backend --entrypoint=tasks-bearer-api --auth-scheme=bearer --out=contracts/openapi-bearer.json
goort gen agents --check --format=json --dir=backend --out=AGENTS.md --contracts=backend/.goort/contracts --openapi=contracts/openapi-bearer.json,contracts/openapi-cookie.json --sdk-dir=frontend/src/gen/sdk-bearer,frontend/src/gen/sdk-cookie --workflow-doc=../../docs/cli/ai-workflow.md --readme=README.md --auth-scheme=bearer
```

## Boundaries

- Local CLI checks run at Trust Tier 0 and cannot approve merges or releases.
- Escalate `ESCALATE_TO_HUMAN` findings and Ratchet `REVIEW` decisions to a human reviewer.
