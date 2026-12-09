# P1b-1 Limitations and Unverified Scope

This document records the explicit limitations, Trust Tier boundaries, and known P1a-4 constraints preserved by `goort verify` (ADR-037).

## 1. Trust Tier & Isolation Boundaries
- **Trust Tier 0 Only:** `goort verify` always reports `trustTier: 0`. Local execution never self-promotes to Trust Tier 1, even when `--full` passes all stages.
- **Candidate Code Execution (`D08`):** `go_build_vet_test`, `runtime_registry_parity`, and `real_http_e2e` execute candidate code. Environment variable sanitization (`PATH`, `HOME`, `TMPDIR`) is not OS-level isolation; passing `--candidate-trust=untrusted` without verified OS isolation blocks these stages (`BLOCKED`, `ESCALATE_TO_HUMAN`).
- **R05 / Trust Tier 1:** `go install` distribution (R05) and live GitHub Trust Tier 1 controller enforcement remain separate tracks outside P1b-1.

## 2. Fast Mode (`--fast`) Boundaries
- **Provisional Scope:** `--fast` uses incremental AGC caching (`NoCache: false`) and marks provisional Ratchet evaluation (`PROVISIONAL_VALID`) as non-authoritative.
- **Unverified Stages:** Go build/vet/test, Fresh OpenAPI/SDK drift, bidirectional `oasdiff` compatibility, strict TypeScript typechecking, real HTTP E2E, and independent verifiers are `NOT_RUN` in `--fast` mode.
- **Non-Authoritative PASS:** A `--fast` `PASS` must never be used alone as release or merge approval.

## 3. Full Mode (`--full`) Unconfigured Stages
- Optional stages (`runtime_registry_parity`, `real_http_e2e`, `independent_tests`, `contract_ratchet`, `openapi_compat`, `openapi_drift`, `sdk_drift`, `typescript_typecheck`) are reported as `NOT_APPLICABLE` when not configured, or `NOT_RUN` (causing overall failure) if explicitly required via `--require-stage` without configuration. They are never reported as `PASS` when skipped.

## 4. Preserved P1a-4 Wire & Schema Constraints (§11)
- **`int64_string` vs `int64_text` Sign Rules:** Verified in `TestP1b1_GroupF_F08_P1a4WireContractRegression` that both JSON body (`int64_string`) and path/query/header (`int64_text`) enforce Go `isStrictInt64String` and OpenAPI `^-?[0-9]+$` (rejecting `+42`, accepting `-42`, leading zeros, and `int64` min/max boundaries).
- **Duplicate JSON Keys:** Go `encoding/json/v2` rejects duplicate JSON object keys on request decoding, while browser `JSON.parse` / `response.json()` uses last-writer-wins semantics for response bodies. This known browser-side constraint is documented and not masked.
- **Email Format Validation:** TypeScript runtime validation uses Valibot's `v.email()` approximation rather than full RFC 5322 grammar parity with Go `net/mail`.
- **SDK Generation Latency:** `BenchmarkSDKGen_Small` (`1.246s–1.830s`) remains above the 1s RFC hypothesis due to Fresh AGC + Node.js startup overhead (`verify` Fast mode meets its budgets: unchanged p95 `46.29ms <= 250ms`, single-file edit p95 `337.18ms <= 500ms`).
