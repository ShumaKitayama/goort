# ADR-030: GOort v0.1-P0e-1 Revision 2 — Independent Audit Remediation

- **Status:** Ready for Independent Review
- **Date:** 2026-12-05
- **Target Phase:** v0.1-P0e-1 Revision 2
- **Audit Reference Commit:** `855fc4db772e2921dfcb633c457b8f1438e08f84` (`v0.1-p0e1-baseline`, tree `d9183fc848f64aab6338298100ebbd5238ae80ff`)
- **Trust Tier 1 Status:** **NOT VERIFIED** (A06–A12 deferred to P0e-2; live GitHub Rulesets/Branch Protection unverified).

---

## 1. Scope & Baseline Preservation
- Preserves `v0.1-p0e1-baseline` (`855fc4d`) and `ADR-029` unmodified.
- Remediates the 7 audit findings scoped to P0e-1 Revision 2: **A01, A02, A03, A04, A05, A15, A16**.
- Defers **A06–A12** to P0e-2, **A13** to OSS distribution, and **A14** to separate formatting. P1a (OpenAPI / TypeScript SDK) has not started.

---

## 2. Finding-by-Finding Before-Fix FAIL / After-Fix PASS Summary

Raw before-fix FAIL log: `docs/evidence/v0.1-P0e1-revision2-before-fix.log` (recorded on `4bb0ae9`, pre-fix code identical to `855fc4d`).
Raw after-fix PASS log: `docs/evidence/v0.1-P0e1-revision2-verification.log`.

| Finding | Reproduction Condition | Before-Fix Result | Root Cause & Fix | After-Fix Result | Regression Test |
|---|---|---|---|---|---|
| **A01** | Adding new `goort:"non_sensitive"` leaf field (with `omitzero` + `AllowUnknownOutputFields: true`, new op, new app, nested DTO, ptr, slice) | `FAIL`: `decision=PASS privacy=NOT_APPLICABLE` | `evalPrivacyChange` only flagged `unknown`/`sensitive` on `FIELD_ADDED`. Added `GOORT-RATCHET-PRIV-004` (`REVIEW`, `SafetyFloor: true`) for new `non_sensitive` leaf fields and bumped `PolicyEvalSemanticsVersion` to `goort.ratchet.eval/v2`. | `PASS` (`Privacy=REVIEW`, `Decision=REVIEW`) | `tools/internal/policy/audit_a01_a02_test.go` (`TestAuditA01_NewNonSensitiveFieldMustRequirePrivacyReview`) |
| **A02** | Adding required (`OmitNever`) `OutputNullable: true` output field | `FAIL`: `NewClientToOldServer=POTENTIALLY_BREAKING` | `evalOutputFieldAdded` treated `OutputNullable` as `POTENTIALLY_BREAKING` even when `OmitNever`. Now all `OmitNever` output additions return `CompatBreaking` in `NewClientToOldServer`. | `PASS` (`CompatBreaking`) | `tools/internal/policy/audit_a01_a02_test.go` (`TestAuditA02_RequiredNullableOutputAddIsBreakingNewToOld`) |
| **A03** | Explicit migration of `goort.snapshot/v1` baseline to `v2` | `N/A` (no v1->v2 migration path existed; `LoadSnapshotDir` rejected v1) | Added `MigrateV1ToV2` (`tools/internal/contracts/migrate.go`) & `goort snapshot --migrate-v1-to-v2`: validates v1 digests/semantics, maps leaf `"none"`->`"unknown"` (never `"non_sensitive"`), stages & verifies v2 in separate dir, preserves v1 untouched. | `PASS` | `tools/internal/contracts/migrate_test.go` (`TestAuditA03_MigrateV1ToV2`) |
| **A04** | (1) Dynamic SRE options (`dynGlobal()`, `dynDeadline()`); (2) Sub-ms `500µs` & `1500µs` `Deadline` | `FAIL`: dynamic SRE returned `StatusMatch` (`diffs=[]`); `500µs` truncated to `0` -> `5000ms` | Added `DeadlineNs` across `internal/schema/sre.go`, `registry.go`, `app.go`, `agc`, `contracts`, `parity`. Removed `/ 1_000_000` truncation in `entrypoint.go`. `parity.go` now emits `StatusUnknown` when `GlobalConcurrency` or any `EffectiveLimits` field is `nil`. | `PASS` (`StatusUnknown` for dynamic; `StatusMatch` for `500µs` & `1500µs`) | `tools/parity/audit_a04_a15_test.go` (`TestAuditA04_DynamicSREUnknownAndSubMsPrecision`) |
| **A05** | Non-omitted `nil` slice on real loopback TCP wire vs docs | `Docs Mismatch`: `http-wire-contract.md` claimed `nil -> null`, whereas runtime `FormatNilSliceAsEmpty(true)` emits `[]` | Aligned `docs/contracts/http-wire-contract.md` with canonical `[]` wire behavior and added explicit real-TCP assertions in `wire_contract_test.go` for `nilSlice == []`, `emptyArr == []`, and `omitzero` omission. | `PASS` | `wire_contract_test.go` (`TestWireContract_RealLoopbackHTTP`) |
| **A15** | Invalid static `TrustedOrigins` (`"https://app.example.test/path"`, `"https://app.example.test?q=1"`, `"not-an-origin"`) | `FAIL`: AGC exited `0` while `goort.New` rejected them | `resolveEntrypoint` in `tools/internal/agc/entrypoint.go` now validates every static origin via stdlib `http.NewCrossOriginProtection().AddTrustedOrigin(orig)` and emits `GOORT-AGC-001` `ERROR`. | `PASS` (AGC exits `1` matching runtime) | `tools/parity/audit_a04_a15_test.go` (`TestAuditA15_InvalidStaticCSRFOriginsRejectedByAGC`) |
| **A16** | Incremental `./...` after adding a new subpackage with a second Health App | `FAIL`: `NoChangeFastPath` returned 1 entrypoint instead of 2 | Added `PackageTreeDigest` to `WorkspaceManifest` (`cache.go`) and `computeWorkspacePackageTreeDigest` in `incremental.go`. Any package/file tree change bypasses FastPath and falls back to `LimitedPackagesLoader`. | `PASS` (2 entrypoints matching Fresh) | `tools/internal/agc/audit_a16_test.go` (`TestAuditA16_IncrementalDetectsNewlyAddedSubpackage`) |

---

## 3. Full Regression Verification (`scripts/verify_p0e1_revision2.sh`)
- Root zero external deps (`GOWORK=off go list -m all` -> `github.com/goort-dev/goort`): `PASS`
- Build, `go vet`, functional tests across `root`, `adapters/otel`, `tools` (including real loopback TCP `TestWireContract_RealLoopbackHTTP`): `PASS`
- `-race -count=1` across all 3 modules: `PASS`
- All 10 Fuzz targets (`3s` each: `FuzzStrictJSONBody`, `FuzzSensitiveDecode`, `FuzzValidateIDs`, `FuzzCheckNoDuplicateJSONKeys`, `FuzzDiffSnapshotSets`, `FuzzPolicyDecode`, `FuzzPolicyEvaluate`, `FuzzParseApprovalBlock`, `FuzzParseProtectedContext`, `FuzzApprovalSubjectDigest`): `PASS`

---

## 4. Isolated Single-Package Performance (`Darwin/arm64`, Apple M1, no `-race`)
From `docs/evidence/v0.1-P0e1-revision2-verification.log`:
- `BenchmarkHealth-8`: `3585 ns/op`, `7010 B/op`, `33 allocs/op` (target `<= 5 µs`)
- `BenchmarkCreateOrder-8`: `8945 ns/op`, `9734 B/op`, `71 allocs/op` (target `<= 10 µs`, `<= 10,000 B`, `<= 80 allocs`)
- `PolicyEngine_Medium` (`N=100` warm): `min=3.166µs`, `p50=4.333µs`, `p95=7µs`, `max=29.625µs`
- `DiffPlusPolicy_Medium` (`N=100` warm): `min=11.666µs`, `p50=14.583µs`, `p95=20.375µs`, `max=42.292µs`
- `ApprovalPlusGate` (`N=100` warm): `min=2.416µs`, `p50=2.583µs`, `p95=4.75µs`, `max=9.5µs` (target `<= 10 ms`)
- `FreshLocalGate_Medium` (`N=100` warm): `min=184.655ms`, `p50=229.938ms`, `p95=347.060ms`, `max=439.476ms` (target `<= 500 ms`)
- `NoChangeFastPath` (`N=100` warm): `min=10.035ms`, `p50=12.596ms`, `p95=22.672ms`, `max=24.012ms`
- `SingleFileChange` (`N=20` warm): `min=239.216ms`, `p50=291.480ms`, `p95=361.526ms`, `max=424.687ms`
- `NewPackageAdded` (`N=20` warm): `min=174.923ms`, `p50=202.300ms`, `p95=257.869ms`, `max=308.180ms`
- `PackageDeleted` (`N=20` warm): `min=181.497ms`, `p50=214.269ms`, `p95=318.778ms`, `max=360.342ms`

---

## 5. Handover to P0e-2 & P1a Gate
- **Unresolved in P0e-2:** A06 (Tier self-attestation), A07 (Evidence provenance), A08 (Unregistered required verification IDs), A09 (Candidate env isolation wiring), A10 (CI triggers), A11 (Fork/Merge Queue/Check spoofing), A12 (Live GitHub Rulesets/Branch Protection).
- **Current Gate Status:** `Trust Tier 1: NOT VERIFIED`. Do NOT enable `goort-gate` as a required merge gate or start P1a until independent re-verification of ADR-030 (by Codex / Work & Project Owner) completes.
