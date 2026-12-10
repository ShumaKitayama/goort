# ADR-037: P1b-1 Unified Verification Harness (`goort verify`)

- **Status:** Ready for Independent Review
- **Date:** 2026-12-09
- **Target:** GOort v0.1-P1b-1
- **Specification:** `docs/rfc/v0.1-p1b1-unified-verification-harness-spec.md`
- **Previous ADR:** `docs/adr/ADR-036-p1a4-runtime-validated-sdk.md`
- **Implementation Commit:** `dd2f8077571516188624d3bcee05e57cfb73e4d3` (Tree: `6b438fc71977df4c5742d7d79f28d49cb6f7bd5f`)

## 1. Context
Through P1a-4, GOort established static AGC analysis, incremental caching, contract snapshots/ratchet, OpenAPI 3.1.1 projection, bidirectional `oasdiff` compatibility, and runtime-validated TypeScript SDK generation. However, these capabilities were exposed as separate subcommands (`check`, `snapshot`, `diff`, `gen openapi`, `gen sdk`, `gate`). P1b-1 unifies them under `goort verify --fast` and `goort verify --full` without re-implementing existing verification engines or relaxing safety/trust boundaries.

## 2. Architecture & Design Decisions
1. **Unified Verification Package (`tools/internal/verify`):**
   - `plan.go`: Deterministically constructs and validates execution DAGs (`BuildPlan`, `ValidatePlan`) via Kahn's topological sort with lexicographical tie-breaking and SHA-256 `planDigest`. Rejects unknown/duplicate stage IDs, cyclic/self dependencies, exclusion of mandatory stages, and `--require-stage` / `--exclude-stage` referencing stages unsupported in the selected mode (exit code 2).
   - `exec.go`: Executes external binaries strictly via `exec.CommandContext` argv arrays (zero shell interpolation), enforces timeouts/cancellation and bounded stdout/stderr (`4 MiB` default), redacts secrets (`RedactSecrets`), validates approved binaries (`ValidateApprovedTool`), and parses `go test -json` streams fail-closed (`ValidateGoTestJSONStream`, rejecting 0-test, skip-only, and truncated runs at both test and package completion levels).
   - `runner.go`: Computes `gate.ComputeTreeDigest` before and after verification to detect mid-run source mutations (`INVALID`, `GOORT-VERIFY-MUTATED`), runs AGC over the full workspace so `--entrypoint` cannot hide violations in another entrypoint, propagates `--tags` / `BuildFlags` uniformly to AGC and `go build`/`vet`/`test`, runs independent Full stages concurrently via `sync.WaitGroup.Go` (or sequentially with `--sequential`), enforces `TrustCandidateCodeExec` isolation checks across Go test, SDK drift, and TypeScript typecheck, enforces pre-spawn cryptographic SHA-256 verification of the pinned `sdkgen` (`package-lock.json`, `config.json`, `generate.mjs`), `typescript@6.0.3` (`bin/tsc`, `lib/tsc.js`), and the **entire installed `node_modules` tree** (`PinnedNodeModulesTreeSHA256`, 767 regular files including `typescript/lib/_tsc.js`, `@hey-api/openapi-ts`, `valibot`, and transitive dependencies, rejecting symlinks) via `sdkgen.NodeRunner` and `sdkgen.VerifyPinnedTSC` before launching any Node.js process, and never mutates source, snapshots, OpenAPI, or SDK files.
2. **CLI Integration (`tools/internal/cli/verify.go`):**
   - Rejects missing mode, simultaneous `--fast --full`, unsupported `--require-stage` for the selected mode, and forbidden self-attested flags (`--trusted`, `--tier`, `--trust-tier`, `--approved`, `--skip-required-verification`, `--parity-result`) with exit code `2`.
   - Emits `protocol.Envelope` v0.1 JSON containing all §8 fields (`protocolVersion`, `verificationMode`, `verificationScope`, `sourceIdentity`, `stageResults`, `diagnostics`, `affectedOperations`, `ratchetDecision`, `nextActions`, `limitations`, `execution`, `trustTier`).
3. **Trust & Ratchet Semantics:**
   - `trustTier` is hardcoded to `0`; `--full` never self-promotes to Trust Tier 1.
   - Ratchet `REVIEW`, `BLOCK`, and `INVALID` decisions are preserved (exit code `1`), never flattened to `PASS`.

## 3. P1a-4 Regression Findings (§11)
- **`int64_string` vs `int64_text`:** Verified in `TestP1b1_GroupF_F08_P1a4WireContractRegression` with URL-escaped path/query parameters (`%2B42`), OpenAPI `^-?[0-9]+$` projection, and live Node.js execution of the generated TypeScript SDK against `httptest.Server` (`+42` rejected pre-send as `validation_error` in path, query, and body; `-42`, 65-char leading-zero `int64`, and `int64` min/max boundaries accepted HTTP 200; `9223372036854775808` rejected; `WeakSet` and `rawRequest` present in `goort-runtime.gen.ts`).
- **Preserved Known Constraints:** Duplicate JSON response key handling (browser `JSON.parse` last-writer-wins) and Valibot `v.email()` approximation remain transparently documented in `docs/evidence/p1b1/limitations.md`.

## 4. Verification & Performance Results (Observed on `dd2f807`)
- **`./scripts/verify_p1b1.sh`:** Exited `0` (`ALL CHECKS PASSED`). All 3 Go modules build/vet/test/race, all 10 fuzz targets (3s each), and all fail-closed selected test suites (P1a-0..P1a-4 + P1b-1 + F03 negative self-tests) passed.
- **Root External Dependencies:** `GOWORK=off go list -m all` = `github.com/ShumaKitayama/goort` (0 external dependencies).
- **Fast Mode CLI Latency (`mediumapp`, N=20):**
  - Unchanged (`F04`): median `29.67ms`, p95 `30.52ms`, max `35.23ms` (budget `p95 <= 250ms`: **PASS**).
  - Single-file edit (`F05`): median `178.37ms`, p95 `181.41ms`, max `191.87ms` (budget `p95 <= 500ms`: **PASS**).
- **Full Mode Sequential (`F06`, `mediumapp`):** Total `12079.0ms` (`agc_fresh` `120.4ms`, `go_build_vet_test` `9817.0ms`, `snapshot_check` `2.9ms`, `static_diagnostics` `0.0ms`, `openapi_drift` `2.8ms`, `sdk_drift` `945.7ms`, `typescript_typecheck` `1176.9ms`).
- **Root HTTP Runtime (`F07`, `-count=5`):**
  - `BenchmarkHealth`: `2285–2386 ns/op` (`7009 B/op`, `33 allocs/op`) — within `5µs/op` target.
  - `BenchmarkCreateOrder`: `5775–6029 ns/op` (`9731–9732 B/op`, `71 allocs/op`) — within `10µs/op` target (5/5 runs).
- **SDKGen (`BenchmarkSDKGen_Small/Large`, `-count=3`):** Small `888.6–926.8 ms/op`, Large `955.6–961.0 ms/op`.
