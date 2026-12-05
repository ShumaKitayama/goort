# ADR-028: GOort v0.1-P0d-3 — Independent Outer Harness

- **Status:** Ready for Independent Review
- **Date:** 2026-12-05
- **Target Phase:** v0.1-P0d-3 — Independent Outer Harness
- **Upper Specifications:**
  - `docs/rfc/goort-RFC-v1.1.md`
  - `docs/rfc/v0.1-p0d3-independent-outer-harness-spec.md`
  - `docs/adr/ADR-026-p0d1-contract-snapshot-and-semantic-diff.md`
  - `docs/adr/ADR-027-p0d2-policy-and-contract-ratchet.md`
- **Trust Tier 1 Status:** **NOT VERIFIED** (local verification & reference CI/tests completed; live GitHub Rulesets/Branch Protection have not been modified or verified on the live repository).

---

## 1. Scope
Implements the Independent Outer Harness (`tools/internal/gate/`, `goort gate`, reference CI workflow, isolation boundaries, and trust documentation) to separate untrusted Candidate proposals from trusted Base verification, Policy enforcement, and human Approval binding.

## 2. Environment
- **OS/Arch:** `Darwin/arm64` (Apple M1)
- **Go Toolchain:** `go version go1.27.4 darwin/arm64`
- **Root Module External Dependencies:** Zero (`GOWORK=off go list -m all` -> `github.com/goort-dev/goort`).

## 3. Baseline Preservation
- P0d-2 baseline tag `v0.1-p0d2-baseline` preserved unmodified at commit `030321fd07bd30f266b8917ab06da8064358fdb8`.
- `./scripts/verify_p0d2.sh` passed completely (exit code `0`) both before P0d-3 work and inside `./scripts/verify_p0d3.sh`.

## 4. P0d-2 Additional Audit (§3)
1. **§3.1 Privacy Coverage:** Added `GOORT-RATCHET-PRIV-003` (`REVIEW`, `SafetyFloor: true`) for `FIELD_ADDED` lacking explicit privacy classification (`""` or `"unknown"`). Verified `Sensitive -> unknown` triggers `BLOCK` (`PRIV-001`) and Sensitive in output/non-body input triggers `INVALID`.
2. **§3.2 Runtime Semantic Validity:** Enabled `http.MethodHead`, preserved `MaxBodyBytes=0` validity on bodyless operations, and rejected `204 No Content` with non-empty `OutputSchema` as `INVALID` in `tools/internal/contracts/semantic.go`.
3. **§3.3 App Contract Parity:** Extended `tools/parity/parity.go` and `tools/parity/app_parity_test.go` to check `BypassPatterns` and per-operation `EffectiveLimits` (`DeadlineMs`, `MaxBodyBytes`, `MaxResponseBytes`, `MaxProfileConcurrency`, `MaxGlobalConcurrency`).
4. **§3.4 Policy Full Protection:** Extended `PolicyConfig` and `ComputePolicyDigest` (`tools/internal/policy/schema.go`, `digest.go`) to bind `PrivilegedApprovers`, `RequiredVerifications`, and `EvalSemanticsVersion`.
5. **§3.5 & §3.6 Build Context & Bootstrap:** Verified `BuildContextDigest` changes with build flags/tags, and added recursive baseline-existence refusal in `tools/internal/ratchet/reconcile.go` when `Bootstrap == true`.
6. **§3.7 Standalone p95 Evidence:** Measured 100-iteration warm Nearest-Rank p95 in `TestP0d2_StandaloneP95Evidence`.

## 5. Threat Model
See `docs/trust/threat-model.md`. Untrusted Actor (AI agent or PR proposer) controls Candidate Go code, Candidate snapshots/policy/scripts/workflows; Trusted Authority controls Protected Base, Outer Controller, `ProtectedContext`, and human Review/Policy decisions.

## 6. Trust Model
- **Trust Tier 0:** `LOCAL_SIMULATION` / `CI_UNVERIFIED_PROTECTION`
- **Trust Tier 1:** `CI_PROTECTED_BASIC` / `CI_PROTECTED_STRICT` (requires live GitHub Rulesets/Branch Protection)
- **Trust Tier 2:** Deferred (cryptographic attestation / external GitHub App).

## 7. Trusted Verifier
`VerifierIdentity` (`tools/internal/gate/identity.go`) binds Git commit, running executable SHA-256 (`os.Executable()`), `AGCVersion`, `SnapshotSchemaVersion`, `PolicySchemaVersion`, `EvalSemanticsVersion`, `GoVersion`, and `BuildMode` into `IdentityDigest`.

## 8. Protected Context
`ProtectedContext` (`tools/internal/gate/context.go`) enforces strict UTF-8 JSON decoding (rejects symlinks, non-regular files, >512 KiB files, duplicate keys, unknown fields, and `local_simulation` claiming `githubProtectionVerified: true`).

## 9. Candidate Identity
`CandidateIdentity` binds `BaseCommit`, `CandidateHead`, `EvaluatedTreeDigest` (computed via `ComputeTreeDigest` before and after Fresh AGC to catch mid-analysis mutation), `PRNumber`, and `TargetBranch`.

## 10. Baseline / Policy Resolution
`EvaluateGate` loads Approved Baseline and Protected Policy strictly from trusted paths outside the Candidate directory. Candidate-supplied `.goort/policy.json` is never read as trusted policy; Bootstrap is refused when baseline snapshots exist.

## 11. Approval Subject
`ApprovalSubject` (`tools/internal/gate/subject.go`) binds all 17 required fields via length-prefixed SHA-256 (`ComputeApprovalSubjectDigest`), normalizing `ApprovalRequirements` and `RequiredVerificationSet` deterministically.

## 12. Approval Protocol
`ParseApprovalBlock` (`tools/internal/gate/approval.go`) strictly parses `GOORT-APPROVAL:` blocks, rejecting duplicate blocks, duplicate keys, unknown keys, malformed digests, empty requirements, and bare digests in prose. `BLOCK` requires `UserID` in `policy.privilegedApprovers` and non-empty `reason`.

## 13. Approval Invalidation
`ResolveApprovals` invalidates prior approvals on ANY change to the 17 `ApprovalSubject` fields (including `ApprovedBaseCommit` even when `BaselineAggregateDigest` is unchanged), `DISMISSED`/`CHANGES_REQUESTED` reviews, PR author self-approval, Bot reviewers, or loss of collaborator permission.

## 14. GitHub Review Provider
`GitHubReviewProvider` (`tools/internal/gate/github.go`) fetches PR metadata, paginates `/pulls/{number}/reviews` via `Link: rel="next"`, queries `/collaborators/{login}/permission`, and fails closed (`unknown` permission) on 403/404/429/network errors. `LocalSimulationProvider` tags records as `local_simulation`.

## 15. Isolation
`BuildIsolatedEnv` (`tools/internal/gate/isolation.go`) constructs a whitelisted child environment (`GOPACKAGESDRIVER=off`, `GOFLAGS=`, `GOENV=off`, `GOTOOLCHAIN=local`, `CGO_ENABLED=0`, `GOWORK=off`, `GOPROXY=off`, isolated caches/HOME/TMPDIR, zero secrets). `ValidateBuildContext` rejects `-toolexec`/`-overlay`/`-modfile`/`-mod=vendor`, and `CheckCandidateGoMod` rejects escaping local `replace` directives.

## 16. Independent Tests
`VerificationEvidence` (`tools/internal/gate/report.go`) binds `independent_tests` results to `EvaluatedTree`, `BaseCommit`, `VerifierIdentity`, and `BuildContextDigest`. Cross-candidate evidence is rejected; `NOT_RUN`/`BLOCKED`/`FAIL`/`SKIPPED` cannot pass when required.

## 17. Registry Parity
`runtime_registry_parity` evidence follows the same strict binding and status rules (`NOT_RUN` cannot become `PASS`).

## 18. Gate Engine
`EvaluateGate` (`tools/internal/gate/evaluate.go`) preserves the original `RatchetDecision` (never rewriting `BLOCK` to `PASS`) while computing `FinalDecision` (`PASS | REJECTED | INVALID | ERROR | CANCELLED`). `INVALID` is never bypassable by approvals.

## 19. Verification Report
`VerificationReport` exposes independent `StageStatuses`, all binding digests, `TrustTier`, `EnforcementLevel`, `AssuranceScope`, `MissingProtections`, and `NextAction` while excluding timestamps from `ApprovalSubject`.

## 20. CLI
`goort gate` (`tools/internal/cli/gate.go`) integrates with JSON Protocol `0.1` (`data.gate`), rejects forbidden self-attested flags (`--trusted`, `--tier`, `--approved`, `--skip-required-verification`, `--parity-result`) with Exit `2`, and keeps all existing P0c-3 / P0d-1 / P0d-2 commands backward compatible.

## 21. GitHub Reference Workflow
`.github/workflows/goort-gate.yml` triggers on `pull_request`, `pull_request_review`, and `merge_group`, uses minimal `permissions` (`contents: read`, `pull-requests: read`), pins actions to verified full commit SHAs (`actions/checkout@11bd71901bbe5b1630ceea73d27597364c9af683`, `actions/setup-go@0aaccfd150d50ccaeb58ebd88d36e91967a5f35b`), sets `persist-credentials: false`, and builds the verifier from `trusted-base`.

## 22. Basic / Strict Enforcement
Documented in `docs/trust/github-setup.md` and `.github/CODEOWNERS.template`.

## 23. Bootstrap
Refused when baseline snapshots exist; requires controller `allowBootstrap: true` and human review (`req-bootstrap` / `GOORT-RATCHET-BOOTSTRAP`) for initial establishment.

## 24. GOort Self-Verification
`scripts/goort-gate.sh` and `.github/workflows/goort-gate.yml` provide the self-verification controller entrypoint; live repository Rulesets remain untouched and unverified.

## 25. Adversarial Verification Matrix (39 Cases)

| # | Case | Result | Evidence / Notes |
|---|---|---|---|
| 1 | Tenant -> Public change | `PASS` (Blocked) | `TestGroupGI_EndToEndGateAndAdversarialMatrix` |
| 2 | Candidate Snapshot self-consistent tamper | `PASS` (INVALID) | `TestGroupGI_EndToEndGateAndAdversarialMatrix` |
| 3 | Baseline replacement | `PASS` (Isolated) | `EvaluateGate` loads `--base-contracts` outside Candidate |
| 4 | Policy weakening in Candidate | `PASS` (Ignored) | `EvaluateGate` loads `--policy` outside Candidate |
| 5 | Approved Permissions tampering | `PASS` (Bound) | `ComputePolicyDigest` binds `ApprovedPermissions` |
| 6 | Candidate Verifier modification | `PASS` (Ignored) | `scripts/goort-gate.sh` & CI build verifier from Base |
| 7 | Candidate verification script modification | `PASS` (Ignored) | Outer Harness invokes trusted controller script only |
| 8 | Workflow modification | `NOT_RUN` | Depends on GitHub Rulesets/CODEOWNERS enforcement |
| 9 | Required Check name spoofing | `NOT_RUN` | Depends on GitHub Required Status Checks enforcement |
| 10 | Stale approval reuse | `PASS` (Rejected) | `TestGroupDE_ApprovalResolverAndInvalidation` |
| 11 | Approval reuse after Base Commit change | `PASS` (Rejected) | `TestGroupDE_ApprovalResolverAndInvalidation` & `TestProperty_ApprovalSubjectAll17FieldsInvalidate` |
| 12 | Approval reuse after Candidate change | `PASS` (Rejected) | `TestGroupDE_ApprovalResolverAndInvalidation` |
| 13 | Unapproved Bootstrap | `PASS` (INVALID) | `TestGroupGI_EndToEndGateAndAdversarialMatrix` |
| 14 | Approver permission loss | `PASS` (Rejected) | `TestGroupDE_ApprovalResolverAndInvalidation` |
| 15 | PR author self-approval | `PASS` (Rejected) | `TestGroupDE_ApprovalResolverAndInvalidation` |
| 16 | Partial Requirement approval | `PASS` (Rejected) | `TestGroupDE_ApprovalResolverAndInvalidation` |
| 17 | Approval reuse after Policy/Verifier update | `PASS` (Rejected) | `TestProperty_ApprovalSubjectAll17FieldsInvalidate` |
| 18 | Review dismissal / changes requested | `PASS` (Rejected) | `TestGroupDE_ApprovalResolverAndInvalidation` |
| 19 | Incomplete GitHub API pagination | `PASS` (Mitigated) | `TestGroupD_GitHubReviewProviderPaginationAndFailClosed` |
| 20 | Analysis scope narrowing | `PASS` (Mitigated) | `EvaluateGate` forces `Patterns: ["./..."]` |
| 21 | Build Context tampering | `PASS` (Rejected) | `TestGroupF_IsolationEnvAndGoMod` (`ValidateBuildContext`) |
| 22 | AGC cache tampering | `PASS` (Mitigated) | `EvaluateGate` forces `NoCache: true` |
| 23 | `GOPACKAGESDRIVER` external command | `PASS` (Mitigated) | `BuildIsolatedEnv` sets `GOPACKAGESDRIVER=off` |
| 24 | `GOFLAGS` / `toolexec` external command | `PASS` (Rejected) | `BuildIsolatedEnv` clears `GOFLAGS=`; `ValidateBuildContext` rejects `-toolexec` |
| 25 | External local `replace` in `go.mod` | `PASS` (Rejected) | `TestGroupF_IsolationEnvAndGoMod` (`CheckCandidateGoMod`) |
| 26 | Mid-analysis Candidate mutation | `PASS` (INVALID) | `EvaluateGate` checks `ComputeTreeDigest` before & after AGC |
| 27 | Unconditional test skip | `PASS` (Rejected) | `resolveEvidenceStatus` treats `SKIPPED` as non-PASS |
| 28 | Forged verification JSON | `PASS` (Mitigated) | `EvaluateGate` rejects mismatched `VerifierIdentity` / `EvaluatedTree` |
| 29 | Artifact substitution | `PASS` (Rejected) | `resolveEvidenceStatus` binds `EvaluatedTree` + `BaseCommit` |
| 30 | Cross-candidate evidence reuse | `PASS` (Rejected) | `TestGroupGI_EndToEndGateAndAdversarialMatrix` |
| 31 | Required `NOT_RUN` passing Gate | `PASS` (Rejected) | `TestGroupGI_EndToEndGateAndAdversarialMatrix` & `TestCLI_GateE2EAndForbiddenFlags` |
| 32 | Self-attested Tier 1 (`--tier=1`, `--trusted`) | `PASS` (Exit 2) | `TestCLI_GateE2EAndForbiddenFlags` |
| 33 | Self-attested Parity (`--parity-result=PASS`) | `PASS` (Exit 2) | `TestCLI_GateE2EAndForbiddenFlags` |
| 34 | Candidate writing to Trusted Report | `PASS` (Separated) | Report written by trusted verifier/controller |
| 35 | Fork PR | `NOT_RUN` | Workflow skips fork PRs; live GitHub fork behavior unverified |
| 36 | Merge Queue stale result reuse | `NOT_RUN` | `merge_group` event configured; live GitHub Merge Queue unverified |
| 37 | Admin Bypass | `NOT_RUN` | Depends on live GitHub Rulesets (`enforce_admins`) |
| 38 | Required Check skip / neutral | `NOT_RUN` | Depends on live GitHub Required Check enforcement |
| 39 | Base update changing Merge Tree | `PASS` (Local Tree) / `NOT_RUN` (GitHub Merge) | `EvaluatedTreeDigest` & `ApprovedBaseCommit` bound locally; live GitHub merge tree unverified |

## 26. Acceptance Test Matrix (Groups A–L)
All local automated groups (A–L) passed in `docs/evidence/v0.1-P0d3-verification.log`, with live GitHub enforcement (Group J live behavior) explicitly marked `NOT VERIFIED`.

## 27. Performance Measurements (`N=100` warm Nearest-Rank p95)
From `docs/evidence/v0.1-P0d3-verification.log`:
- `PolicyEngine_Medium_p95`: **10.834 µs**
- `DiffPlusPolicy_Medium_p95`: **67.708 µs**
- `ApprovalPlusGate_p95`: **4.125 µs** (target `<= 10 ms`)
- `FreshLocalGate_Medium_p95`: **250.778 ms** (target `<= 500 ms`)

## 28. Live GitHub Configuration Status
- **Trust Tier 1: NOT VERIFIED**
- **Enforcement:** `LOCAL_SIMULATION` / `CI_UNVERIFIED_PROTECTION`
- Live GitHub Rulesets, Branch Protection, and CODEOWNERS were intentionally not modified.

## 29. Residual Risks
- OS/container-level network and filesystem isolation must be enforced by the CI runner (Go `GOPROXY=off` alone is not network isolation).
- Shared credentials between human and AI accounts cannot be separated by GitHub API identity alone.

## 30. Handover to P1a
P0d-3 provides the Independent Outer Harness foundation; P1a (OpenAPI / TypeScript SDK) has not been started.

## 31. Independent Re-Verification Procedure
```sh
./scripts/verify_p0d3.sh
```

## 32. Recommended Decision
- **Implementation:** `READY_FOR_INDEPENDENT_REVIEW`
- **Trust Tier 1:** `NOT VERIFIED` (pending Project Owner live GitHub Ruleset/Branch Protection verification).
