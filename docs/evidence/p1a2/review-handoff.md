# P1a-2 Codex Independent Review Handoff

## 1. Commit & Tree Identity
- **Repository:** `https://github.com/ShumaKitayama/goort`
- **Branch:** `p1a-2/c04-c05-evidence-sync`
- **Baseline Commit:** `62dd2a4cc4bf7b0df2068e5b48e8cdecc892b6b4` (Tree: `f7ae465ce780f8fa4e92e944fb6b6c1d87afc1a8`)
- **Prior PR #8 Merge Base:** `e0c956ca0a311e8c944ca2d4bcb5aaea4bc1f234`
- **Prior PR #9 Merge Base:** `ecf08e2914ae46d3a15dc7f70d9412ac81460d17`
- **Prior PR #10 Merge Base:** `45cd3cd0ee230665573451dce26262178c24d1f3`
- **Implementation Commit (Rev 4, verified clean code/tests):** `d3df6e1be2d99a3a9887897d0636818ea6a12d61` (Tree: `3ca92c70e516eb0fb719641a9fc754008dc33d2b`)
- **Submission Commit (docs/evidence only):** recorded on `HEAD` after this commit (diff vs `d3df6e1be2d99a3a9887897d0636818ea6a12d61` is docs/evidence-only).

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
git checkout d3df6e1be2d99a3a9887897d0636818ea6a12d61
GOORT_OASDIFF_BIN=/tmp/goort-p1a2-tools/oasdiff ./scripts/verify_p1a2.sh
```

## 5. Known Boundaries
- Local `Tier 0 (local_untrusted)` check only; does not prove runtime registry parity, business authorization, or protected CI approval.
- See `docs/evidence/p1a2/oasdiff-coverage.md` for `oasdiff v1.42.0` vs GOort Graph coverage boundaries.
