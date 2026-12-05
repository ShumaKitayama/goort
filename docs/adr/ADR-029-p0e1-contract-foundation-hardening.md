# ADR-029: GOort v0.1-P0e-1 — Contract Foundation Hardening

- **Status:** Ready for Independent Review
- **Date:** 2026-12-05
- **Target Phase:** v0.1-P0e-1 — Contract Foundation Hardening
- **Audit Reference Commit:** `1bc2ad1b387eb5a062bfc64a3dcc2317fc124f31` (`v0.1-p0d3-baseline`)
- **Trust Tier 1 Status:** **NOT VERIFIED** (live GitHub Rulesets/Branch Protection unverified; P0e-2 Trust Boundary Hardening pending).

---

## 1. Audit & Baseline Preservation
- **Audit Reference Commit:** `1bc2ad1b387eb5a062bfc64a3dcc2317fc124f31` (`v0.1-p0d3-baseline`).
- **Root Module External Dependencies:** Zero (`GOWORK=off go list -m all` -> `github.com/goort-dev/goort`).

## 2. Individual Resolutions for Independent Audit Findings (H-01 – H-06, H-14)

### H-01: New Operation & Nested DTO Privacy Evaluation
- **Root Cause:** `DiffSnapshotSets` previously emitted only an operation-level `OPERATION_ADDED` digest event without walking `InputSchema` / `OutputSchema` fields, and `diffFieldList` did not recurse into newly added nested struct/slice fields.
- **Fix:** Added `emitAddedOperationFields` and `emitNestedAddedFields` in `tools/internal/contracts/diff.go` so every added Operation (including in a new App), nested struct, pointer, and slice element emits `FIELD_ADDED` with full `schema.FieldSchema`, preserving `ChangeSetDigest` binding.
- **Regression Evidence:** `TestPrivacyE2E_GoSourceToPolicy` (`tools/internal/policy/privacy_e2e_test.go`) drives `Go Source -> Fresh AGC -> Snapshot -> Semantic Diff -> Policy Engine` across 12 scenarios.

### H-02: Privacy Three-State Semantics (`SENSITIVE` / `NON_SENSITIVE` / `UNKNOWN`)
- **Root Cause:** Plain Go types defaulted to `PrivacyNone = "none"`, conflating unclassified fields with safe non-sensitive fields.
- **Fix & Selection Rationale:**
  - Chose **Option A + C** (Go struct tag `goort:"non_sensitive"` combined with `Sensitive[T]` and Protected Policy `PRIV-001`–`PRIV-004`) because it adds zero runtime wrapper types, preserves zero external deps, and keeps cognitive load minimal for both humans and AI agents.
  - Defined `PrivacyUnknown ("unknown")`, `PrivacyNonSensitive ("non_sensitive")`, `PrivacySensitive ("sensitive")`, retaining `PrivacyNone ("none")` solely for legacy v1 recognition (`IsUnclassified()`). Conflicting `Sensitive[T]` + `non_sensitive` tag is rejected.
  - Bumped `SchemaIRVersion` (`goort.schema/v2` in `tools/internal/agc/graph.go`) and `SnapshotSchemaVersion` (`goort.snapshot/v2` in `tools/internal/contracts/snapshot.go`) so legacy v1 `"none"` snapshots are never silently reinterpreted as `non_sensitive`.
  - Added `GOORT-RATCHET-PRIV-004` (`REVIEW`, `SafetyFloor: true`) when an existing `unknown`/`none` field is newly asserted `non_sensitive`.

### H-03: Shared Canonical Effective SRE Settings Resolver
- **Root Cause:** `app.go`/`profile.go` and `tools/internal/agc/entrypoint.go` resolved SRE limits independently, causing drift on explicit `0`, negative options, and `GET` `MaxBodyBytes`.
- **Fix:** Extracted pure, zero-dep `ResolveProfile` and `ResolveEffectiveLimits` into `internal/schema/sre.go`, shared identically by `app.go`, `profile.go`, and `tools/internal/agc/{entrypoint.go,extractor.go,summary.go}`. AGC emits `ERROR` (`GOORT-AGC-001`) on static negative limits, resolves `0` to defaults, enforces `MaxBodyBytes = 0` on `GET`/`HEAD`, and marks dynamic expressions `nil` (`UNKNOWN`).
- **Regression Evidence:** `TestH03_EffectiveSREResolverParity` (`tools/parity/h03_h04_test.go`).

### H-04: Dynamic CSRF `TrustedOrigins` Parity (`UNKNOWN` vs `MATCH`)
- **Root Cause:** Dynamic `TrustedOrigins` produced `nil` in `CSRFContract.TrustedOrigins`, which `tools/parity/parity.go` skipped (`TrustedOrigins != nil`), allowing a false `StatusMatch`.
- **Fix:** Added `TrustedOriginsState` (`"STATIC_EMPTY" | "STATIC_NON_EMPTY" | "UNKNOWN"`) to `agc.CSRFContract`, and `StatusUnknown` to `tools/parity/parity.go`. When `TrustedOriginsState == "UNKNOWN"`, `CompareContractJSON` returns `StatusUnknown` (never `StatusMatch`).
- **Regression Evidence:** `TestH04_DynamicTrustedOriginsNeverMatches` (`tools/parity/h03_h04_test.go`).

### H-05: Directional Output Compatibility & `AllowUnknownOutputFields` Scoping
- **Root Cause:** `evalOutputFieldAdded` returned `(POTENTIALLY_BREAKING, POTENTIALLY_BREAKING)` regardless of `omitzero`, and `AllowUnknownOutputFields` relaxed both directions symmetrically.
- **Fix:** `evalOutputFieldAdded(f schema.FieldSchema)` in `tools/internal/contracts/compatibility.go` now evaluates `NewClientToOldServer` independently (`COMPATIBLE` for `omitzero`, `POTENTIALLY_BREAKING` for nullable non-`omitzero`, `BREAKING` for required non-`omitzero`). In `tools/internal/policy/evaluate.go`, `AllowUnknownOutputFields` relaxes **only** `OldClientToNewServer` and records `"allowUnknownOutputFields applied to oldClientToNewServer only"`.
- **Regression Evidence:** `TestH05_DirectionalOutputCompatibility` (`tools/internal/policy/policy_test.go`) and `TestIndependentExpectedCompatibilityMatrix` (`tools/internal/contracts/contracts_test.go`).

### H-06: HTTP Wire Contract Fixed via Real Loopback HTTP
- **Suite:** `TestWireContract_RealLoopbackHTTP` (`wire_contract_test.go`) verified `GET / POST / PUT / PATCH / DELETE`, implicit `HEAD` on `GET`, `204 No Content`, `int64` string encoding, `int32`, finite `float64` (NaN rejected), `time.Time` RFC 3339, `required`/`optional`/`nullable`/`omitzero`, `nil` slice vs `[]`, nested DTOs, RFC 9457 Problem Details (`application/problem+json` on `ErrorSpec` 409 & validation 400), and `App.InspectRegistry()` over real `127.0.0.1:0` loopback TCP.
- **OpenAPI `HEAD` Representation Analysis:** Documented in `docs/contracts/http-wire-contract.md` (Option A implicit capability recommended for P1a to maintain 1:1 `OperationID` parity). No OpenAPI generator was implemented in P0e-1.

## 3. Acceptance Test Results
All functional tests, `-race -count=1` across all 3 modules (`root`, `adapters/otel`, `tools`), and 5 Fuzz targets (3s each) passed in `docs/evidence/v0.1-P0e1-verification.log` (`scripts/verify_p0e1.sh`, exit code `0`).

## 4. Isolated Performance Measurements (H-14)
Executed in Step `[5]` of `scripts/verify_p0e1.sh` (single-package, no `-race`, no parallel package contention, `N=100` warm Nearest-Rank):
- `PolicyEngine_Medium`: `min=2.25µs`, `p50=2.917µs`, `p95=4.625µs`, `max=26.708µs`
- `DiffPlusPolicy_Medium`: `min=8.334µs`, `p50=10.25µs`, `p95=13.084µs`, `max=26.25µs`
- `ApprovalPlusGate`: `min=1.666µs`, `p50=1.792µs`, `p95=3.166µs`, `max=4.083µs` (target `<= 10 ms`)
- `FreshLocalGate_Medium`: `min=150.363ms`, `p50=185.875ms`, `p95=208.772ms`, `max=281.604ms` (target `<= 500 ms`)

## 5. Residual Issues & Handover to P0e-2 / P1a
- **P0e-2 Pending Items (Out of Scope for P0e-1):**
  - H-07: Preventing Tier 1 self-attestation via `ProtectedContext`
  - H-08: Anti-forgery provenance for external `VerificationEvidence`
  - H-09: Rejecting unregistered required verification IDs
  - H-10: Wiring `BuildIsolatedEnv` into actual AGC subprocess execution
  - H-11: CI Workflow trigger/execution fixes (`.github/workflows/goort-gate.yml`)
  - H-12: Fork PR / Merge Queue / Check spoofing hardening
  - H-13: Live GitHub Rulesets / Branch Protection verification (`Trust Tier 1: NOT VERIFIED`)
  - H-15 / H-16: OSS License / module path / README alignment
- **P1a Entry Conditions:** Independent Review approval of ADR-029; P0e-1 guarantees accurate Contract Projection, Privacy three-state IR, SRE Effective Limits, Directional Compatibility, and HTTP Wire Contract as the canonical input for P1a OpenAPI & TypeScript SDK generation.
