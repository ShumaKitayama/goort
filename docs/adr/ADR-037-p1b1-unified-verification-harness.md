# ADR-037: P1b-1 Unified Verification Harness (`goort verify`)

- **Status:** Ready for Independent Review
- **Date:** 2026-12-09
- **Target:** GOort v0.1-P1b-1
- **Specification:** `docs/rfc/v0.1-p1b1-unified-verification-harness-spec.md`
- **Previous ADR:** `docs/adr/ADR-036-p1a4-runtime-validated-sdk.md`
- **Implementation Commit:** `dd03c6dcd889f76815ce152ee0e593368bbf0677` (Tree: `7919f9fbbaffc769cd3ad3880d5eb73ce3175a49`)

## 1. Context
Through P1a-4, GOort established static AGC analysis, incremental caching, contract snapshots/ratchet, OpenAPI 3.1.1 projection, bidirectional `oasdiff` compatibility, and runtime-validated TypeScript SDK generation. However, these capabilities were exposed as separate subcommands (`check`, `snapshot`, `diff`, `gen openapi`, `gen sdk`, `gate`). P1b-1 unifies them under `goort verify --fast` and `goort verify --full` without re-implementing existing verification engines or relaxing safety/trust boundaries.

## 2. Architecture & Design Decisions
1. **Unified Verification Package (`tools/internal/verify`):**
   - `plan.go`: Deterministically constructs and validates execution DAGs (`BuildPlan`, `ValidatePlan`) via Kahn's topological sort with lexicographical tie-breaking and SHA-256 `planDigest`. Rejects unknown/duplicate stage IDs, cyclic/self dependencies, and exclusion of mandatory stages.
   - `exec.go`: Executes external binaries strictly via `exec.CommandContext` argv arrays (zero shell interpolation), enforces timeouts/cancellation and bounded stdout/stderr (`4 MiB` default), redacts secrets (`RedactSecrets`), validates approved binaries (`ValidateApprovedTool`), and parses `go test -json` streams fail-closed (`ValidateGoTestJSONStream`, rejecting 0-test, skip-only, and truncated runs).
   - `runner.go`: Computes `gate.ComputeTreeDigest` before and after verification to detect mid-run source mutations (`INVALID`, `GOORT-VERIFY-MUTATED`), runs AGC over the full workspace so `--entrypoint` cannot hide violations in another entrypoint, runs independent Full stages concurrently via `sync.WaitGroup.Go` (or sequentially with `--sequential`), enforces `TrustCandidateCodeExec` isolation checks, and never mutates source, snapshots, OpenAPI, or SDK files.
2. **CLI Integration (`tools/internal/cli/verify.go`):**
   - Rejects missing mode, simultaneous `--fast --full`, and forbidden self-attested flags (`--trusted`, `--tier`, `--trust-tier`, `--approved`, `--skip-required-verification`, `--parity-result`) with exit code `2`.
   - Emits `protocol.Envelope` v0.1 JSON containing all §8 fields (`protocolVersion`, `verificationMode`, `verificationScope`, `sourceIdentity`, `stageResults`, `diagnostics`, `affectedOperations`, `ratchetDecision`, `nextActions`, `limitations`, `execution`, `trustTier`).
3. **Trust & Ratchet Semantics:**
   - `trustTier` is hardcoded to `0`; `--full` never self-promotes to Trust Tier 1.
   - Ratchet `REVIEW`, `BLOCK`, and `INVALID` decisions are preserved (exit code `1`), never flattened to `PASS`.

## 3. P1a-4 Regression Findings (§11)
- **`int64_string` vs `int64_text`:** Verified in `TestP1b1_GroupF_F08_P1a4WireContractRegression` that both JSON body (`int64_string`) and path/query/header (`int64_text`) enforce `isStrictInt64String` and OpenAPI `^-?[0-9]+$` (`+42` rejected with HTTP 400, `-42`/leading-zeros/`int64` bounds accepted with HTTP 200).
- **Preserved Known Constraints:** Duplicate JSON response key handling (browser `JSON.parse` last-writer-wins) and Valibot `v.email()` approximation remain transparently documented in `docs/evidence/p1b1/limitations.md`.

## 4. Verification & Performance Results (Observed on `dd03c6d`)
- **`./scripts/verify_p1b1.sh`:** Exited `0` (`ALL CHECKS PASSED`). All 3 Go modules build/vet/test/race, all 10 fuzz targets (3s each), and all fail-closed selected test suites (P1a-0..P1a-4 + P1b-1 + F03 negative self-tests) passed.
- **Root External Dependencies:** `GOWORK=off go list -m all` = `github.com/ShumaKitayama/goort` (0 external dependencies).
- **Fast Mode CLI Latency (`mediumapp`, N=20):**
  - Unchanged (`F04`): median `45.13ms`, p95 `46.29ms`, max `46.43ms` (budget `p95 <= 250ms`: **PASS**).
  - Single-file edit (`F05`): median `254.39ms`, p95 `337.18ms`, max `370.27ms` (budget `p95 <= 500ms`: **PASS**).
- **Full Mode Sequential (`F06`, `mediumapp`):** Total `25832.2ms` (`agc_fresh` `173.2ms`, `go_build_vet_test` `23190.2ms`, `snapshot_check` `4.5ms`, `static_diagnostics` `0.1ms`, `openapi_drift` `3.7ms`, `sdk_drift` `1305.2ms`, `typescript_typecheck` `1134.4ms`).
- **Root HTTP Runtime (`F07`, `-count=5`):**
  - `BenchmarkHealth`: `3601–3686 ns/op` (`7010 B/op`, `33 allocs/op`) — within `5µs/op` target.
  - `BenchmarkCreateOrder`: `9055, 9478, 10067, 10144, 12195 ns/op` (`9734–9736 B/op`, `71 allocs/op`).
- **SDKGen (`BenchmarkSDKGen_Small/Large`):** Small `1.246s–1.830s`, Large `1.356s–1.362s` (1s RFC target remains unmet, documented in `limitations.md`).
