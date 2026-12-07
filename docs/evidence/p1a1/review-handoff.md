# P1a-1 Codex Independent Review Handoff

## 1. Commit & Tree Identity
- **Repository:** `https://github.com/ShumaKitayama/goort`
- **Branch:** `p1a-1/fix-errorspec-parity`
- **Baseline Commit:** `6983ce5f9b535ebd07abbfd8b46d293652bb0c54` (Tree: `60bbf0b2f2a3a1537995da31b3006794b7353a71`)
- **Prior PR #5 Merge Base:** `bb5de1765863a69ce6c6d22bfeb10d196e78343b`
- **Implementation Commit (Rev 3, verified clean code/tests):** `45eace803e7344ff5307d0f9b228a934ef333cb1` (Tree: `6aee01d59d4d5d5d5db5e0057daabe227f071a0b`)
- **Submission Commit (docs/evidence only):** recorded on `HEAD` after this commit (diff vs `45eace803e7344ff5307d0f9b228a934ef333cb1` is docs/evidence-only).

## 2. Key Implementation Files
- `tools/internal/openapi/document.go` — OAS 3.1.1 types, `x-goort-*` extensions, `MarshalCanonicalJSON`
- `tools/internal/openapi/schema.go` — Schema IR -> JSON Schema 2020-12 projection, `int64` stringified range, `Sensitive` rules
- `tools/internal/openapi/errors.go` — RFC 9457 `ProblemDetails`, declared + framework error responses
- `tools/internal/openapi/project.go` — `Project(res, opts)` entrypoint selection, path/method/collision checks, `AuthAssumption`
- `tools/internal/openapi/validate.go` — Fail-closed structural self-check (`ValidateDocument`, local-only `$ref`)
- `tools/internal/cli/gen.go` & `tools/internal/cli/cli.go` — `goort gen openapi` (`NoCache: true`, `--check`, `--out=-`, atomic write)
- `tools/internal/openapi/testdata/oas311-schema.json` — Pinned official OAS 3.1.1 JSON Schema (`2025-02-13`, local `#/` refs only)
- `tools/internal/openapi/p1a1_acceptance_test.go` — Acceptance tests (`P1a1-A02..H02`, `jsonschema/v6` OAS 3.1.1 validation, loopback TCP wire parity)
- `tools/internal/openapi/bench_test.go` — `BenchmarkProjector_{Small,Medium,Large}`
- `tools/internal/cli/gen_e2e_test.go` — CLI E2E tests (`P1a1-A01, A04, A06, G04, G05`)
- `scripts/verify_p1a1.sh` — Full verification gate

## 3. Reproduction Commands
```bash
git checkout 45eace803e7344ff5307d0f9b228a934ef333cb1
./scripts/verify_p1a1.sh
```

## 4. Known Boundaries & Unverified Items
- `x-goort-auth-assumption.status` is `DECLARED_UNVERIFIED` (static analysis does not prove runtime token verification).
- `R05` and live GitHub `Trust Tier 1` settings are out of scope for P1a-1.
- P1a-2 (`oasdiff` compatibility gate) and P1a-3 (SDK generation) are intentionally not implemented.
