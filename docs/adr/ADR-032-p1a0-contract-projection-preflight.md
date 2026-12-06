# ADR-032: P1a-0 Contract Projection Preflight

- **Status:** Ready for Independent Review
- **Date:** 2026-12-06
- **Spec Revision:** GOort P1a-0 Implementation Spec v1.0
- **Baseline Commit:** `1082617438409297d4d79c0638537e65c0c91383` (Tree: `d92895dd6f476a5da463bf2c4b0e9cbfce373156`)
- **Verified Implementation Commit:** `15da9a445f7b15bbab081c2dbf7360aa877ce201` (Tree: `8600343e4abaf9f6666aec6477ecfa7571f46bb2`)
- **Branch:** `p1a-0/contract-projection-preflight`

---

## 1. Status & Scope Boundary

This ADR records the implementation and verification of **P1a-0 (Contract Projection Preflight)** prior to P1a-1 OpenAPI 3.1 / TypeScript SDK generation.

- **Not in scope / Remaining separate tracks:**
  - OpenAPI 3.1 / TypeScript SDK generation (P1a-1+) was NOT started.
  - **R05** (public submodule versioning / `replace` distribution) was NOT modified.
  - **Trust Tier 1** live GitHub Rulesets / Branch Protection / signed Evidence production deployment remain `NOT VERIFIED` (`Owner判断待ち`).

---

## 2. Background & Objectives

Independent audit of `1082617` revealed 4 HIGH and 2 supporting gaps where Go declarations, Fresh/Incremental AGC Graph, Runtime Registry, Contract Snapshot/Diff, and live HTTP behavior could diverge:
- **R01:** `required *T` allowed `null` at HTTP 200; optional non-pointer inputs with unsatisfied zero values were accepted at registration and rejected on omission.
- **R02:** Output DTO constraints (`min`, `max`, `minLen`, `maxLen`, `uuid`, `email`) were projected into Graph/Registry but unenforced at HTTP runtime, and `evalConstraintChange` applied input-direction compatibility to output constraints.
- **R03:** `InteractiveRead` on a Body-bearing route resolved `MaxBodyBytes=0`, bypassing `http.MaxBytesReader`.
- **R04:** `tryTargetedIncremental` only invalidated 1 hop of `revDeps` and `fingerprintPackageFiles` trusted `size + mtime`.
- **A01-extra:** `scalar -> slice` (`FIELD_TYPE_CHANGED`) did not emit `FIELD_ADDED` for newly introduced element leaves, skipping `PRIV-003`/`004`.
- **R06:** `verify_p0e2.sh` ran a non-existent test name (`TestP0d1_PerformanceTargets`), which exited `0` with `[no tests to run]`.

---

## 3. Design Decisions & Rejected Alternatives

1. **Shared Schema & SRE Rules (`internal/schema`):**
   - Extended `schema.ValidateFieldRules(src, f, stringTag, isPtr)` and `schema.ValidateRouteBodyLimits(hasBody, resolved)` so Runtime (`internal/schema/reflect.go`, `app.go`) and Static Analysis (`tools/internal/schemaparity/extract.go`, `tools/internal/agc/extractor.go`) share a single canonical rule set rather than duplicating validation logic.
   - *Rejected alternative:* Separate validation logic in `tools/` only — rejected because Runtime and AGC would drift.
2. **Output Enforcement in `internal/binding/json.go` (`prepareOutputValue`):**
   - Enforced constraints recursively on wire-emitted output values before `WriteHeader` using existing `validateStringConstraints`, `validateIntConstraints` (exact `int64`), and `validateFloatConstraints`, returning a safe internal error (converted to `500 INTERNAL_ERROR` in `pipeline.go` with no raw value or PII leakage).
   - *Rejected alternative:* Re-parsing marshaled JSON bytes — rejected to avoid extra allocations on the hot path (`BenchmarkHealth` / `BenchmarkCreateOrder` remain within 5 µs / 10 µs targets).
3. **Directional Constraint Compatibility (`tools/internal/contracts/compatibility.go`):**
   - Added `isInput bool` to `evalConstraintChange(oldC, newC, isInput)`. Output constraint changes invert OCNS/NCOS relative to input constraint changes.
4. **Full BFS Reverse Closure & Content SHA-256 (`tools/internal/agc`):**
   - Expanded `tryTargetedIncremental` BFS loop to traverse all transitive `revDeps`, removed the `size == old.Size && mtime == old.ModTimeUnixNano` shortcut in `fingerprintPackageFiles`, and bumped `CacheSchemaVersion` to `goort.agc.cache/v2` (`.goort/cache/v2`).
   - **P1a-1+ Policy:** Official OpenAPI / TypeScript SDK generation MUST always use **Fresh Graph (`NoCache: true`)**.
5. **Fail-Closed Selective Test Runner (`scripts/verify_selected_tests.py`):**
   - Uses `go test -mod=readonly -count=1 -json` and fails closed on 0 tests, skip-only, unexpected failure, non-zero exit, or malformed JSON.

---

## 4. Per-Finding Root Cause, Changes, Reproduction & Results

| Finding | Root Cause | Modified Files | Before (`1082617`) | After (`9a39cbe`) |
|---|---|---|---|---|
| **R01** | `ValidateFieldRules` did not reject `required *T`, Path `*T`, or optional non-pointer zero-value violations | `internal/schema/tags.go`, `internal/schema/reflect.go`, `tools/internal/schemaparity/extract.go` | `required *string` accepted `null` with `200` (`verification-before.log`) | Registration & Fresh AGC reject; HTTP tests `P1a0-A01..B06` PASS |
| **R02** | `prepareOutputValue` only checked `NaN/Inf` and nil slices; `evalConstraintChange` ignored `isInput` | `internal/binding/json.go`, `tools/internal/contracts/{compatibility,diff}.go` | Output `Quantity=0` (`min=1`) returned `200` (`verification-before.log`) | Returns `500 INTERNAL_ERROR` with no raw value/PII; 4-way compat PASS (`P1a0-C01..C09`) |
| **R03** | `InteractiveRead` + Body resolved `MaxBodyBytes=0`; `bind.go` skipped `MaxBytesReader` when `<= 0` | `internal/schema/sre.go`, `app.go`, `internal/binding/bind.go`, `tools/internal/agc/extractor.go` | `MaxBodyBytes=8` + `InteractiveRead` returned `200` for >8B body (`verification-before.log`) | Registration & AGC (`GOORT-SRE-001`) reject; `413` over loopback & chunked TCP (`P1a0-D01..D06`) |
| **R04** | `tryTargetedIncremental` processed only 1 hop of `revDeps`; `fingerprintPackageFiles` skipped SHA-256 on matching `size+mtime` | `tools/internal/agc/{incremental,cache}.go` | `leaf->mid->api` edit: Incremental returned `"value"`, Fresh `"other"` (`verification-before.log`) | Full BFS + always-hash + `cache/v2`; Incremental matches Fresh on all 3 projections (`P1a0-E01..F02`) |
| **A01-extra** | `diffField` emitted `FIELD_TYPE_CHANGED` without `FIELD_ADDED` for newly introduced `Element` | `tools/internal/contracts/diff.go` | Structural `scalar->slice` skipped `PRIV-003` | Emits `FIELD_ADDED` + `emitNestedAddedFields`; `COMP-001 BLOCK` + `PRIV-003 REVIEW` (`P1a0-G01..G03`) |
| **R06** | `go test -run` exited `0` when 0 tests matched | `scripts/verify_selected_tests.py`, `scripts/verify_p1a0.sh` | Non-existent `TestP0d1_PerformanceTargets` exited `0` (`verification-before.log`) | Fail-closed JSON verifier rejects 0 tests, skip-only, malformed JSON (`P1a0-I01..I03`) |

---

## 5. Breaking Changes, Schema/Cache Versions & Migration

- **Breaking Input Declaration Tightening (R01/R03):**
  - `required *T` inputs, `*T` Path parameters, optional non-pointer inputs whose zero value violates constraints (e.g., `int32` `min=1`), optional non-pointer objects containing `required` children, and Body routes with `InteractiveRead` are now rejected at both `goort.New` and Fresh AGC.
  - Existing test fixtures containing these invalid patterns were updated to compliant types:
    - `internal/schema/schema_test.go`: `Nested nested` -> `goort:"required"`
    - `tools/internal/schemaparity/parity_test.go`: `Limit int32` -> `*int32`, `Weight float64` -> `*float64`, `Nested NestedItem` -> `goort:"required"`
  - **Migration Guidance:** Change `required *T` to `T`; change optional constrained `T` to `*T` or add `required`; change Body-bearing `InteractiveRead` routes to `InteractiveWrite` (or default).
- **Cache Version:** `CacheSchemaVersion` bumped from `goort.agc.cache/v1` to `goort.agc.cache/v2` (`.goort/cache/v2`). No automatic migration of old cache files is needed (cache is safely regenerated).
- **Previously Unenforced Output Constraints:** Snapshots storing output constraints (`min`, `max`, `minLen`, `maxLen`, `uuid`, `email`) now enforce them at HTTP runtime (`500 INTERNAL_ERROR` on violation). Previously saved approved snapshots are NOT rewritten automatically.

---

## 6. Acceptance Test Matrix

All 44 acceptance IDs (`P1a0-A01` through `P1a0-I03`) are indexed in [`docs/evidence/p1a0/test-matrix.json`](../evidence/p1a0/test-matrix.json) and verified in [`docs/evidence/p1a0/verification-after.log`](../evidence/p1a0/verification-after.log).

---

## 7. Performance & Measurement Conditions

Hardware/OS: Apple M1 (`darwin/arm64`, 8 CPUs), Go `go1.27.4`, `GOWORK=off`, `-mod=readonly`.

| Benchmark / Target | Before (`1082617`) | After (`9a39cbe`) | Threshold / Verdict |
|---|---|---|---|
| `BenchmarkHealth` (5 runs, median) | `3641 ns/op`, `7010 B/op`, `33 allocs/op` | `3669 ns/op`, `7010 B/op`, `33 allocs/op` | `<= 5 µs/op` — PASS |
| `BenchmarkCreateOrder` (5 runs, median) | `9710 ns/op`, `9735 B/op`, `71 allocs/op` | `9110 ns/op`, `9735 B/op`, `71 allocs/op` | `<= 10 µs/op` — PASS |
| `BenchmarkCreateOrderConstrained` (5 runs, median) | N/A (added in P1a-0) | `6739 ns/op`, `8954 B/op`, `59 allocs/op` | Recorded baseline — PASS |
| `BenchmarkAGC_SmallFresh` (3 runs, median) | `1059.07 ms/op` | `994.28 ms/op` | No regression — PASS |
| `BenchmarkAGC_MediumFresh` (3 runs, median) | `1194.86 ms/op` | `1017.06 ms/op` | No regression — PASS |
| `TestP0d2_StandaloneP95Evidence` | — | `PolicyEngine_Medium p95=7µs`, `DiffPlusPolicy_Medium p95=19µs` | PASS |
| `TestP0d3_PerformanceTargets` | — | `ApprovalPlusGate p95=5.166µs`, `FreshLocalGate_Medium p95=263.954ms` | `<= 10ms` / `<= 500ms` — PASS |

---

## 8. Unresolved Items & Known Limitations

- **R05 (Public submodule versioning / `replace`):** Excluded per §1.1; remains open.
- **Trust Tier 1 (Live GitHub Rulesets / signed Evidence):** Excluded per §1.1; `Trust Tier 1: NOT VERIFIED`.
- **P1a-1+ (OpenAPI 3.1 / TS SDK generation):** Excluded per §1.1; awaits Codex review & Owner approval.

---

## 9. Implementer's Proposed Assessment (Not Independent Approval)

All P1a-0 requirements (R01–R04, A01-extra, R06) and Codex's 3 review findings (pointer DTO output immutability in `internal/binding/json.go`, defined pointer type `type Count *int32` parity in `tools/internal/schemaparity/extract.go` & `internal/binding/bind.go`, and fail-closed subtest `SKIP` / `verify_p0e2.sh` / `README.md` fixes) are implemented and verified on clean commit `15da9a445f7b15bbab081c2dbf7360aa877ce201` with zero external root dependencies and no performance regression. Status is **`Ready for Independent Review`**.

---

## 10. Focus Points for Codex Independent Review

1. Verify `git diff 15da9a445f7b15bbab081c2dbf7360aa877ce201..HEAD -- . ':!docs/'` is empty.
2. Independently run `./scripts/verify_p1a0.sh` and external-app HTTP/CLI reproductions for R01–R04, A01-extra, R06, `[]*DTO` nil-slice immutability, `type Count *int32`, and subtest `SKIP` rejection.
3. Audit `internal/schema/tags.go` (`validateZeroValueSatisfiesConstraints`) and `internal/binding/json.go` (`validateAndPrepareOutputField`) for any edge cases in nested/slice/pointer combinations.
