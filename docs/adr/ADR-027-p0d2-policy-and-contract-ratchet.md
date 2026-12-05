# ADR-027: GOort v0.1-P0d-2 — Policy & Contract Ratchet

- **Status:** Ready for Independent Review
- **Date:** 2026-12-05
- **Target:** `v0.1-P0d-2` — Policy & Contract Ratchet
- **Baseline Tag:** `v0.1-p0d1-baseline` (`7cb498d21755ec053c574cb3b991cbce9aa74434`)
- **Verification Log:** [v0.1-P0d2-verification.log](../evidence/v0.1-P0d2-verification.log)

---

## 1. Scope
P0d-2 implements the 4-axis Policy Engine (`Security`, `Compatibility`, `Privacy`, `Reliability`), `goort.policy/v1`, `PolicyDigest`, `RatchetRuleCatalog` (`goort.ratchet.rules/v1`), `ApprovalRequirement` generation, local Trust Tier 0 three-way reconciliation (`tools/internal/ratchet`), explicit `--bootstrap`, `goort check --ratchet`, `goort diff --policy=...`, and `goort explain` integration. Out of scope: GitHub API approval verification, protected CI workflows, Merge Queue, and attestation (`P0d-3`).

## 2. Execution Environment
- **OS / Arch / CPU:** `darwin/arm64`, Apple M1
- **Go:** `go version go1.27.4 darwin/arm64`
- **Root Module:** `github.com/goort-dev/goort` (zero external dependencies)
- **Tools Module:** `github.com/goort-dev/goort/tools` (`golang.org/x/tools v0.53.0`)
- **Versions:** Policy `goort.policy/v1`, Ratchet Rules `goort.ratchet.rules/v1`, Eval Semantics `goort.ratchet.eval/v1`, Snapshot `goort.snapshot/v1`, Diff `goort.diff/v1`, Protocol `0.1`

## 3. P0d-1 Preservation & Re-Verification
`v0.1-p0d1-baseline` was preserved untouched. `./scripts/verify_p0d1.sh` passed with exit code `0` across all 3 modules (`root`, `adapters/otel`, `tools`), 3 fuzz targets, and benchmarks before P0d-2 implementation began.

## 4. Diff Coverage Additional Audit (§3.1)
`tools/internal/contracts/diff.go` was hardened with `diffSectionWithCoverage` and per-field residual checks so any changed section or field without a typed `ChangeEvent` emits `UNCLASSIFIED_CONTRACT_CHANGE` even when other sections also changed. Verified via `TestAuditGate_DiffCoverageAndSemanticValidity` (simultaneous Permission + Timeout + Sensitive + Output field mutation).

## 5. Snapshot Semantic Validity Additional Audit (§3.2)
`tools/internal/contracts/semantic.go` (`ValidateAppSemantics`, `ValidateOperationSemantics`) enforces semantic invariants (`GlobalConcurrency > 0`, `SuccessStatus` 200..299, `Tenant` requires `Permission`, `Min <= Max`, `Sensitive` forbidden in output/non-body) inside `BuildSnapshotSet` and `LoadSnapshotDir`. Verified by rejecting `globalConcurrency: -1` with a valid SHA-256 in `TestAuditGate_DiffCoverageAndSemanticValidity`.

## 6. App Contract Parity (§3.3)
`tools/parity/app_parity_test.go` (`TestAppContractParity`) verifies App-level `AppID`, `GlobalConcurrency`, `CSRFContract.Mechanism`, and Operation counts between `BuildSnapshotSet` and runtime `App.InspectRegistry()` on `smallapp` and `mediumapp`.

## 7. Policy Schema (`goort.policy/v1`)
`tools/internal/policy/schema.go` defines `BuiltinDefaultPolicy()` (`conservative-default`) and `LoadPolicyFile` / `ParsePolicyJSON`, rejecting symlinks, duplicate JSON keys, unknown fields, unknown `ruleId`s, and any downgrade of built-in `BLOCK`/`INVALID` safety-floor rules.

## 8. Policy Digest
`ComputePolicyDigest` (`tools/internal/policy/digest.go`) computes a deterministic length-prefixed SHA-256 binding `PolicySchemaVersion`, `RuleSetVersion`, `PolicyEvalSemanticsVersion`, `Profile`, `CompatibilityAssumptions`, sorted `ApprovedPermissions`, and sorted `RuleOverrides`.

## 9. 4-Axis Evaluation Model
`Evaluate` (`tools/internal/policy/evaluate.go`) evaluates each `ChangeEvent` and `RenameCandidate` independently across `security`, `compatibility`, `privacy`, and `reliability` (`BLOCK | REVIEW | INFO | NOT_APPLICABLE`), preserving all axis verdicts and findings.

## 10. Security Rules
`GOORT-RATCHET-SEC-001` (`Tenant->Auth/Public`, `Auth->Public` -> `BLOCK`), `SEC-002` (Permission removed/changed -> `BLOCK`), `SEC-003` (`CSRF` weakened -> `BLOCK`), `SEC-004` (new Public op / unapproved Permission -> `REVIEW`), `SEC-005` (access tightened / approved Permission reused -> `INFO`).

## 11. Compatibility Rules
`GOORT-RATCHET-COMP-001` (`OldClientToNewServer BREAKING` / removal / Method / Path -> `BLOCK`), `COMP-002` (`SUSPECTED_RENAME` / `SUSPECTED_NAMESPACE_MOVE` -> `BLOCK`), `COMP-003` (`NewClientToOldServer BREAKING` / `POTENTIALLY_BREAKING` / `UNKNOWN` -> `REVIEW`), `COMP-004` (both `COMPATIBLE` -> `INFO`).

## 12. Privacy Rules
`GOORT-RATCHET-PRIV-001` (`Sensitive` removed/downgraded -> `BLOCK`), `PRIV-002` (`none -> sensitive` -> `INFO`). `Sensitive` in output or non-body input is rejected as `INVALID` at snapshot/AGC validation.

## 13. Reliability Rules
`GOORT-RATCHET-REL-001` (effective SRE limit removed -> `BLOCK`), `REL-002` (profile/limit adjusted -> `REVIEW`). Negative/zero limits fail semantic validation as `INVALID`.

## 14. UNKNOWN & Unclassified Changes
`UNCLASSIFIED_CONTRACT_CHANGE` maps to `GOORT-RATCHET-VALID-001` (`Decision: INVALID`, `NextAction: FIX`), never auto-passing. Compatibility `UNKNOWN` maps to `REVIEW`.

## 15. Decision Aggregation
Aggregation strictly enforces `INVALID > BLOCK > REVIEW > PASS`. Security improvements never cancel Compatibility breaks (`TestCompoundChangesAndPriorityOrder`).

## 16. Approval Requirements
`ApprovalRequirement`s are generated for every `BLOCK` (`ReasonRequired: true`) and `REVIEW` (`ReasonRequired: false`) finding. `ApprovalState` is `NOT_REQUIRED` | `REQUIRED` | `NOT_EVALUATED` (never `APPROVED` in P0d-2).

## 17. Bootstrap
Explicit `--bootstrap` evaluates initial snapshots without a baseline and returns `Decision: REVIEW`, `ApprovalState: REQUIRED`, Exit `1` (never auto-`PASS`, and never implicitly triggered when `--base` is missing).

## 18. Three-Way Reconciliation
`EvaluateLocalRatchet` (`tools/internal/ratchet/reconcile.go`) runs Fresh AGC (`NoCache: true`) over the full workspace, verifies Candidate Snapshot matches Fresh AGC `AggregateDigest`, validates Baseline Snapshot, runs `DiffSnapshotSets`, and evaluates Policy. Self-consistent tampered Candidate Snapshots fail with `INVALID`.

## 19. CLI & Exit Codes
- `goort check --ratchet --base=<dir> [--policy=builtin|<path>] [--bootstrap]`: rejects `--entrypoint`/package filters (Exit `2`); Exit `0` only on `VALID`+`PASS`; Exit `1` on `INVALID`/`BLOCK`/`REVIEW`; Exit `2` on args/load error; Exit `130` on `SIGINT`.
- `goort diff --base=<dir> [--policy=builtin|<path>]`: keeps `policyEvaluation: "NOT_RUN"` when `--policy` is omitted; Exit `0` even on `BLOCK`/`REVIEW`; Exit `1` on `INVALID`.
- `goort explain <ruleId>` / `--all` includes all `GOORT-RATCHET-*` rules.

## 20. Adversarial & Compound Verification
`TestAdversarialPolicyMatrix` and `TestCompoundChangesAndPriorityOrder` verify all key adversarial and multi-change scenarios, plus `TestCLI_CheckRatchetAndDiffPolicy_E2E` for real binary execution.

## 21. Acceptance Matrix (Groups A–L)

| Group | Scope | Status | Evidence |
|---|---|---|---|
| **A** | P0d-1 Baseline, Diff Coverage, Semantic Validity, App Parity | **PASS** | `TestAuditGate_*`, `TestAppContractParity` |
| **B** | Policy Schema, Safety Floors, Digest, Determinism | **PASS** | `TestPolicyFileSafetyFloorsAndParsing` |
| **C–F** | Security, Compatibility, Privacy, Reliability Rules | **PASS** | `TestAdversarialPolicyMatrix` |
| **G** | Aggregation (`INVALID > BLOCK > REVIEW > PASS`) & Requirements | **PASS** | `TestCompoundChangesAndPriorityOrder` |
| **H** | 3-Way Reconciliation, Tamper Detection, Bootstrap, Tier 0 | **PASS** | `TestThreeWayReconciliationAndTamperDetection` |
| **I** | CLI E2E (`check --ratchet`, `diff --policy`, `explain`, Exit 0/1/2) | **PASS** | `TestCLI_CheckRatchetAndDiffPolicy_E2E` |
| **J** | Adversarial, Compound, Property & Fuzz Testing | **PASS** | `policy_test.go`, `FuzzPolicyDecode`, `FuzzPolicyEvaluate` |
| **K** | Performance Measurements (Medium & Large) | **PASS** | Section 23 below |
| **L** | `GOWORK=off` 3-Module Isolation & Docs | **PASS** | `scripts/verify_p0d2.sh`, `docs/contracts/*` |

## 22. Property & Fuzz Testing
`FuzzPolicyDecode` (146,213 execs) and `FuzzPolicyEvaluate` (183,352 execs) passed 3s fuzzing with 0 failures.

## 23. Performance Results
- `BenchmarkPolicyEvaluate_MediumChange`: **7.04 µs/op**, `6,136 B/op`, `40 allocs/op` (target <= 10 ms — **PASS**)
- `BenchmarkPolicyEvaluate_Large300Routes`: **37.34 µs/op**, `42,810 B/op`, `118 allocs/op`
- `goort diff --policy=builtin` E2E (Medium, n=100): p50 **11.16 ms**, Nearest Rank p95 **11.74 ms** (target <= 100 ms — **PASS**), `1,153 bytes`
- `goort check --ratchet` E2E (Medium, Fresh AGC + 3-way + Policy, n=100): p50 **160.60 ms**, Nearest Rank p95 **211.57 ms** (target <= 500 ms — **PASS**), `3,201 bytes`

## 24. Residual Risks
- Local `.goort/policy.json` and `--base` snapshots are not cryptographically authenticated in Trust Tier 0.
- Handler-internal business authorization remains `UNKNOWN` statically.

## 25. Trust Tier 0 Scope
`TrustTier: 0` explicitly reports `baselineAuthenticityVerified: false` and `verifierIndependenceVerified: false`.

## 26. P0d-3 Handoff
P0d-3 (Independent Outer Harness) binds `RatchetDigests` (`BaselineAggregateDigest`, `CandidateAggregateDigest`, `ChangeSetDigest`, `PolicyDigest`, `BuildContextDigest`, `EvalSemanticsVersion`) with Repository Identity, Base Commit, Candidate Tree, and protected CI / GitHub approval verification.

## 27. Independent Re-Verification
Run `./scripts/verify_p0d2.sh` (`GOWORK=off` across `.`, `adapters/otel`, and `tools` with `-race -count=1`, fuzz targets, and benchmarks).

## 28. Recommended Decision
**READY_FOR_INDEPENDENT_REVIEW**
