# ADR-031: P0e Closure & Trust Boundary Hardening (A03/A16 Closure, P0e-2 A06–A12, OSS Readiness A13–A14)

- **Status:** Ready for Independent Review
- **Date:** 2026-12-06
- **Baseline Tag:** `v0.1-p0e1-rev2-baseline` (`27b7bb2764992e8aab061062c6a8d81a37cabdb6`, preserved unmodified)
- **Prior ADRs:** `ADR-029`, `ADR-030` (both preserved unmodified as historical records)
- **Live CI Trust Tier Status:** `Trust Tier 1: NOT VERIFIED` (live GitHub Rulesets / Branch Protection on `main` remain `Owner判断待ち`)

---

## 1. Context & Scope

Following `ADR-030` (`v0.1-p0e1-rev2-baseline`), independent recheck (`adr030-recheck.log`) and audit findings (`audit-findings.md`) identified remaining P0e-1 Revision 2 gaps (**A03**, **A16**), P0e-2 Trust Boundary Hardening items (**A06–A12**), and OSS distribution/formatting items (**A13**, **A14**).

This ADR records the implementation and verification of all fixes from `27b7bb2` through `v0.1-p0e2-baseline` without modifying `ADR-029`, `ADR-030`, or existing tags, and without starting P1a (OpenAPI / TS SDK generation) or altering live GitHub settings / licensing without Owner approval.

---

## 2. Design Decisions

1. **A03 (Legacy Snapshot Migration & Canonical Path Guards):**
   - Added canonical path & symlink-alias containment checks (`resolveCanonicalPath` + `validateDistinctMigrationPaths`) in [`tools/internal/contracts/migrate.go`](../../tools/internal/contracts/migrate.go) before any staging directory creation or file writes, rejecting self, nested (`--to=<from>/nested-copy`), parent, and symlink-aliased targets.
   - Normalized `CSRFContract.TrustedOriginsState` (`STATIC_NON_EMPTY` / `STATIC_EMPTY` / `UNKNOWN`) and `EffectiveLimits.DeadlineNs` (`*DeadlineMs * 1_000_000` while preserving `DeadlineMs`) during explicit migration (`MigrateV1ToV2` and `MigrateToCurrentV2`, exposed via `--migrate-v1-to-v2` and `--migrate` in [`tools/internal/cli/snapshot_diff.go`](../../tools/internal/cli/snapshot_diff.go)).
2. **A16 (Incremental Package Tree Digest with `node_modules` & `go.mod` Boundaries):**
   - Updated `computeWorkspacePackageTreeDigest` in [`tools/internal/agc/incremental.go`](../../tools/internal/agc/incremental.go) (`goort.agc.pkgtree/v2`) to stop skipping `node_modules` (matching `go list ./...`), while continuing to skip `.`/`_`-prefixed directories and treating subdirectories with `go.mod` as module boundaries (hashing nested `go.mod` paths and skipping their subtrees).
3. **A06 (Verifiable GitHub Protection Proof, No Self-Attested Tier 1):**
   - Added `ProtectionProof` and `ProtectionVerifier` in [`tools/internal/gate/context.go`](../../tools/internal/gate/context.go) and [`tools/internal/gate/provider.go`](../../tools/internal/gate/provider.go), implemented `GitHubReviewProvider.FetchProtectionProof` in [`tools/internal/gate/github.go`](../../tools/internal/gate/github.go) (querying Rulesets API then Branch Protection API), and updated `determineTrustAndEnforcement` in [`tools/internal/gate/evaluate.go`](../../tools/internal/gate/evaluate.go) to reject self-attested `GitHubProtectionVerified=true` when API proof is absent or unprotected.
4. **A07 (Signed & Fresh Verification Evidence):**
   - Extended `VerificationEvidence` in [`tools/internal/gate/report.go`](../../tools/internal/gate/report.go) with `Issuer`, `IssuedAt`, `ExpiresAt`, and `Signature`, and implemented `SignEvidence` / `VerifyEvidence` (HMAC-SHA256, non-zero `ExitCode` rejection on `PASS`, expiry/future skew checks) in [`tools/internal/gate/evidence.go`](../../tools/internal/gate/evidence.go).
5. **A08 (Shared Required Verification Registry):**
   - Added `policy.KnownVerificationIDs` and `policy.ValidateRequiredVerifications` in [`tools/internal/policy/schema.go`](../../tools/internal/policy/schema.go), enforced by both `ValidatePolicyConfig` and `EvaluateGate`.
6. **A09 (Isolated Candidate Subprocess Environment):**
   - Wired `Env []string` through `agc.CommonRequest`, `agc.IncrementalOptions`, `LimitedPackagesLoader.LoadContextWithEnv`, and `FreshPackagesLoader.Env`, and constructed `BuildIsolatedEnv` inside `EvaluateGate` (reusing trusted Go build cache for stdlib while isolating `GOPATH`, `HOME`, `TMPDIR`, and stripping host secrets such as `GITHUB_TOKEN`).
7. **A10 & A11 (Fail-Closed CI Workflow & Context Generation):**
   - Fixed `.github/workflows/goort-gate.yml` (`False` Python boolean, `CTX_FILE` in `env:`, removed fork-skipping `if:`, added fail-closed fork PR rejection and `merge_group` PR resolution via `/repos/{repo}/commits/{sha}/pulls`). Verified by executing the extracted Python script in [`tools/internal/gate/workflow_exec_test.go`](../../tools/internal/gate/workflow_exec_test.go).
8. **A12 & A13 (Owner-Pending Governance & OSS Readiness):**
   - Added [`docs/trust/github-ruleset-proposal.json`](../trust/github-ruleset-proposal.json) and updated [`docs/trust/github-setup.md`](../trust/github-setup.md) (`Owner判断待ち` for live Ruleset activation).
   - Updated [`README.md`](../../README.md) to reflect v0.1-P0 (P0a–P0e) implementation status and document `Owner判断待ち` for `LICENSE` and canonical module path.
9. **A14 (Formatting):**
   - Formatted all 22 unformatted Go files in a dedicated `gofmt`-only commit (`0738f75`).

---

## 3. Audit Finding Matrix (A01–A16)

| ID | Summary | Commit SHA | Evidence | Before / After Verification | Unverified / Notes | Status |
|---|---|---|---|---|---|---|
| A01 | Untyped/non-sensitive privacy classification & ratchet | `27b7bb2` (P0e-1 Rev2) | `docs/evidence/v0.1-P0e2-verification.log` (`TestAuditA01_NewNonSensitiveFieldMustRequirePrivacyReview`) | `go test -race` PASS | — | 修正・検証済み |
| A02 | Required nullable output addition directional compatibility | `27b7bb2` (P0e-1 Rev2) | `docs/evidence/v0.1-P0e2-verification.log` (`TestAuditA02_RequiredNullableOutputAddIsBreakingNewToOld`) | `go test -race` PASS | — | 修正・検証済み |
| A03 | Legacy v1/pre-Rev2 v2 migration (`TrustedOriginsState`, `DeadlineNs`) & canonical path/symlink guard | `3b3e9d8` | `docs/evidence/v0.1-P0e2-a03-a16-before-fix.log` (L3–L8 FAIL), `docs/evidence/v0.1-P0e2-verification.log` (`TestAuditA03_*` PASS) | Before: exit 1 (`CSRF_CONTRACT_CHANGED`, `TIMEOUT_CHANGED`, nested target allowed); After: `contracts` & `cli` PASS (exit 0) | — | 修正・検証済み |
| A04 | Dynamic SRE `UNKNOWN` & sub-ms `DeadlineNs` precision | `27b7bb2` (P0e-1 Rev2) | `docs/evidence/v0.1-P0e2-verification.log` (`TestAuditA04_DynamicSREUnknownAndSubMsPrecision`) | `parity` PASS (`-count=1` & `-race`) | — | 修正・検証済み |
| A05 | Contract/policy semantic validation & safety floors | `27b7bb2` (P0e-1 Rev2) | `docs/evidence/v0.1-P0e2-verification.log` (`policy` & `contracts` suites) | `policy` & `contracts` PASS (`-count=1` & `-race`) | — | 修正・検証済み |
| A06 | Reject self-attested Tier 1; verify GitHub Rulesets/Branch Protection API proof | `a533a21` | `tools/internal/gate/audit_p0e2_test.go` (`TestAuditA06_RejectsSelfAttestedTier1AndVerifiesAPIProof`) | Mock GitHub API PASS under `-count=1` & `-race` | Live GitHub API `Trust Tier 1` は A12 適用まで未成立 (`Trust Tier 1: NOT VERIFIED`) | 修正・検証済み |
| A07 | Signed, fresh, exitCode-checked `VerificationEvidence` | `a533a21` | `tools/internal/gate/evidence.go`, `TestAuditA07_SignedEvidenceVerification` | Unsigned/expired/non-zero exitCode FAIL; HMAC signed PASS (`-count=1` & `-race`) | — | 修正・検証済み |
| A08 | Shared `policy.KnownVerificationIDs` registry | `a533a21` | `tools/internal/policy/schema.go`, `TestAuditA08_RejectsUnknownRequiredVerificationID` | Unknown IDs rejected in `ValidatePolicyConfig` & `EvaluateGate` (`-count=1` & `-race`) | — | 修正・検証済み |
| A09 | `BuildIsolatedEnv` wired into AGC candidate `go/packages` subprocesses | `c34e181`, `d91b2c7` | `tools/internal/gate/audit_p0e2_test.go` (`TestAuditA09_CandidateSubprocessDoesNotInheritSecrets`) | Sentinel `GOORT_AUDIT_SENTINEL_SECRET` & `GITHUB_TOKEN` absent in `go` wrapper env (`-count=1` & `-race`) | — | 修正・検証済み |
| A10 | `.github/workflows/goort-gate.yml` Python `False` & `CTX_FILE` env fix | `c34e181` | `tools/internal/gate/workflow_exec_test.go` (`TestAuditA10_A11_WorkflowContextScriptExecution`) | Extracted Python script execution PASS (`-count=1` & `-race`) | Live GitHub Actions runner 実行は未検証 | 修正・検証済み |
| A11 | Fork PR fail-closed & `merge_group` PR resolution | `c34e181` | `.github/workflows/goort-gate.yml`, `workflow_exec_test.go` | Fork exits non-zero; `merge_group` resolves PR via mock HTTP server PASS | Live GitHub `merge_group` / fork event は未検証 | 修正・検証済み |
| A12 | Live `main` Branch Protection / Ruleset enforcement | `c34e181` | `docs/trust/github-ruleset-proposal.json`, `docs/trust/github-setup.md` | Proposal JSON & docs committed | Live GitHub `main` への Ruleset 適用はリポジトリオーナー承認待ち | Owner判断待ち |
| A13 | README alignment, `LICENSE`, and canonical module path | `4341180` | `README.md` | `README.md` updated to v0.1-P0 status | `LICENSE` 選定および公開モジュールパス確定はオーナー承認待ち | Owner判断待ち |
| A14 | `gofmt` formatting compliance across repository | `0738f75` | `docs/evidence/v0.1-P0e2-verification.log` (`[1/7] gofmt check`) | `gofmt -l .` empty (exit 0) | — | 修正・検証済み |
| A15 | Invalid static CSRF origins rejected by AGC | `27b7bb2` (P0e-1 Rev2) | `docs/evidence/v0.1-P0e2-verification.log` (`TestAuditA15_InvalidStaticCSRFOriginsRejectedByAGC`) | `parity` PASS (`-count=1` & `-race`) | — | 修正・検証済み |
| A16 | Incremental AGC detects `node_modules/` packages & nested `go.mod` boundaries | `3b3e9d8` | `docs/evidence/v0.1-P0e2-a03-a16-before-fix.log` (L12–L15 FAIL), `docs/evidence/v0.1-P0e2-verification.log` (`TestAuditA16_*` PASS) | Before: `NoChangeFastPath` missed `node_modules/health`; After: `agc` PASS (`-count=1` & `-race`) | — | 修正・検証済み |

---

## 4. Verification Summary (`scripts/verify_p0e2.sh`)

Executed `./scripts/verify_p0e2.sh > docs/evidence/v0.1-P0e2-verification.log 2>&1` (exit code `0`):
- **[1/7] `gofmt -l .`:** Clean (no output).
- **[2/7] `GOWORK=off go list -m all`:** `github.com/goort-dev/goort` only (zero external dependencies).
- **[3/7] Build & Vet:** Root, `adapters/otel`, and `tools` all passed.
- **[4/7] Functional Tests (`-count=1`):** All packages in root, `adapters/otel`, and `tools` (`-p 1`) passed.
- **[5/7] Race Detector (`-race -count=1`):** All packages in root, `adapters/otel`, and `tools` passed.
- **[6/7] Fuzz Targets (10 targets × 3s):** `FuzzStrictJSONBody`, `FuzzSensitiveDecode`, `FuzzValidateIDs`, `FuzzCheckNoDuplicateJSONKeys`, `FuzzDiffSnapshotSets`, `FuzzPolicyDecode`, `FuzzPolicyEvaluate`, `FuzzParseApprovalBlock`, `FuzzParseProtectedContext`, `FuzzApprovalSubjectDigest` all passed.
- **[7/7] Isolated Single-Package Benchmarks:**
  - `TestP0d2_StandaloneP95Evidence`: `PolicyEngine_Medium p95=11.459µs`, `DiffPlusPolicy_Medium p95=31.5µs` — PASS.
  - `TestP0d3_PerformanceTargets`: `ApprovalPlusGate p95=4.209µs (target<=10ms)`, `FreshLocalGate_Medium p95=157.228ms (target<=500ms)` — PASS.
  - Note: `tools/internal/contracts` had `[no tests to run]` for `-run '^TestP0d1_PerformanceTargets$'`.
