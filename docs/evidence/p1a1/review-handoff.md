# P1a-1 Codex Independent Review Handoff

## 1. Commit & Tree Identity
- **Repository:** `https://github.com/ShumaKitayama/goort`
- **Branch:** `p1a-1/share-errorspec-validation`
- **Baseline Commit:** `6983ce5f9b535ebd07abbfd8b46d293652bb0c54` (Tree: `60bbf0b2f2a3a1537995da31b3006794b7353a71`)
- **Prior PR #6 Merge Base:** `1e4ede8b4f398c3f57ad7357af2f1613fd20bf3e`
- **Implementation Commit (Rev 4, verified clean code/tests):** `a4ecd5113b97959263a4a3a97905e7b8ec6511d2` (Tree: `20cb33559ac33fddfba51869c605b3674909a07c`)
- **Submission Commit (docs/evidence only):** recorded on `HEAD` after this commit (diff vs `a4ecd5113b97959263a4a3a97905e7b8ec6511d2` is docs/evidence-only).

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
git checkout a4ecd5113b97959263a4a3a97905e7b8ec6511d2
./scripts/verify_p1a1.sh
```

## 4. Known Boundaries & Unverified Items
- `x-goort-auth-assumption.status` is `DECLARED_UNVERIFIED` (static analysis does not prove runtime token verification).
- `R05` and live GitHub `Trust Tier 1` settings are out of scope for P1a-1.
- P1a-2 (`oasdiff` compatibility gate) and P1a-3 (SDK generation) are intentionally not implemented.
