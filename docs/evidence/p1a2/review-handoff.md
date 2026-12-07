# P1a-2 Codex Independent Review Handoff

## 1. Commit & Tree Identity
- **Repository:** `https://github.com/ShumaKitayama/goort`
- **Branch:** `p1a-2/fix-review-findings`
- **Baseline Commit:** `62dd2a4cc4bf7b0df2068e5b48e8cdecc892b6b4` (Tree: `f7ae465ce780f8fa4e92e944fb6b6c1d87afc1a8`)
- **Prior PR #8 Merge Base:** `e0c956ca0a311e8c944ca2d4bcb5aaea4bc1f234`
- **Implementation Commit (Rev 2, verified clean code/tests):** `ba7b8020a87ee977e76cdbe128f9e01023d910fb` (Tree: `ef2c616cafb4bb68fd70d5069b4def0de43275e2`)
- **Submission Commit (docs/evidence only):** recorded on `HEAD` after this commit (diff vs `ba7b8020a87ee977e76cdbe128f9e01023d910fb` is docs/evidence-only).

## 2. Pinned External Tool Reproduction
```bash
GOBIN=/tmp/goort-p1a2-tools GOWORK=off go install github.com/oasdiff/oasdiff@v1.42.0
# Expected binary SHA-256 (darwin/arm64): c76cdd3f75b2c3d87683538e113dc3a20018e83015efcfcff151d5330cd33a40
```

## 3. Key Implementation Files
- `tools/internal/openapi/oas311_validate.go` — Shared offline OAS 3.1.1 meta-schema + external-ref validator
- `tools/internal/openapicompat/types.go` — `goort.openapi-compat/v1` report & decision types
- `tools/internal/openapicompat/runner.go` — `ExecRunner` safe `oasdiff v1.42.0` subprocess adapter
- `tools/internal/openapicompat/compare.go` — `Compare` orchestrator (Fresh AGC x2, full-repo Ratchet, projection x2, bidirectional `oasdiff`, decision synthesis)
- `tools/internal/cli/diff_openapi.go` & `tools/internal/cli/snapshot_diff.go` — `goort diff openapi` CLI
- `tools/internal/openapicompat/p1a2_acceptance_test.go` & `tools/internal/cli/diff_openapi_e2e_test.go` — Acceptance & E2E suites
- `scripts/verify_p1a2.sh` — Full verification gate

## 4. One-Command Verification
```bash
git checkout ba7b8020a87ee977e76cdbe128f9e01023d910fb
GOORT_OASDIFF_BIN=/tmp/goort-p1a2-tools/oasdiff ./scripts/verify_p1a2.sh
```

## 5. Known Boundaries
- Local `Tier 0 (local_untrusted)` check only; does not prove runtime registry parity, business authorization, or protected CI approval.
- See `docs/evidence/p1a2/oasdiff-coverage.md` for `oasdiff v1.42.0` vs GOort Graph coverage boundaries.
