# ADR-026: GOort v0.1-P0d-1 — Contract Snapshot & Semantic Diff

- **Status:** Ready for Independent Review
- **Date:** 2026-12-05
- **Target:** `v0.1-P0d-1` — Contract Snapshot & Semantic Diff
- **Baseline Tag:** `v0.1-p0c3-baseline` (`3b714822b6376e34c8399e8dd628c9ceefcaf3f7`)
- **Verification Log:** [v0.1-P0d1-verification.log](../evidence/v0.1-P0d1-verification.log)

---

## 1. Scope
P0d-1 establishes deterministic, App- and Operation-level canonical contract snapshots (`.goort/contracts/<appId>/{_app.json,<operationId>.json}`), strict `os.OpenRoot`-confined validation and atomic storage, typed Semantic Diff events, 4-state bidirectional compatibility evaluation, non-masking rename/namespace-move candidate detection, `ChangeSetDigest`, and `goort snapshot` / `goort diff` CLI commands. Out of scope: 4-axis Policy Engine (`P0d-2`), approval tuples and protected Outer Harness CI (`P0d-3`).

## 2. Execution Environment
- **OS / Arch / CPU:** `darwin/arm64`, Apple M1
- **Go:** `go version go1.27.4 darwin/arm64`
- **Root Module:** `github.com/goort-dev/goort` (zero external dependencies)
- **Tools Module:** `github.com/goort-dev/goort/tools` (`golang.org/x/tools v0.53.0`)
- **Versions:** Snapshot `goort.snapshot/v1`, Diff `goort.diff/v1`, Aggregate `goort.aggregate/v1`, ChangeSet `goort.changeset/v1`, Schema IR `goort.schema/v1`, Protocol `0.1`

## 3. P0c-3 Preservation & Re-Verification
`v0.1-p0c3-baseline` was preserved untouched. `./scripts/verify_p0c3.sh` passed with exit code `0` across all 3 modules (`root`, `adapters/otel`, `tools`) before P0d-1 edits began.

## 4. AppID & Namespace
`tools/internal/contracts/snapshot.go` enforces `^[a-z][a-z0-9-]{1,62}$` for `AppID` and `^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)+$` for `OperationID`, rejecting Windows reserved names (`con`, `nul`, etc.), `_app` prefixes, path traversal, and filenames > 200 bytes. `tools/internal/agc` tracks `ExplicitAppID` on `StructureEntrypoint`; `BuildSnapshotSet` rejects entrypoints lacking an explicit compile-time constant `Options.AppID`.

## 5. App Contract Projection
Each App emits `_app.json` (`agc.ContractEntrypoint`: `entrypointId`, `globalConcurrency`, `csrfContract`) independently of operation files, enabling 0-operation Apps and preventing operation edits from mutating App-level files.

## 6. Snapshot Schema
`AppSnapshotEnvelope` (`kind: "app"`) and `OperationSnapshotEnvelope` (`kind: "operation"`) carry `snapshotSchemaVersion: "goort.snapshot/v1"`, `contractDigest`, and the normalized `contract`. Source line numbers, file paths, timestamps, cache state, and policy results are excluded.

## 7. Directory Structure
`.goort/contracts/<appId>/_app.json` and `.goort/contracts/<appId>/<operationId>.json`. No aggregate `index.json` or `contracts.lock` is committed, minimizing Git merge conflicts.

## 8. Canonical Serialization
`tools/internal/contracts/canonical.go` normalizes slices (`NormalizeAppContract`, `NormalizeOperationContract`) and uses `encoding/json/v2` with `json.Deterministic(true)` for compact `CanonicalBytes` and 2-space indented `FormatSnapshotFile` with trailing newline.

## 9. Individual Contract Digest
`sha256:<64 lowercase hex>` computed via `crypto/sha256` over `CanonicalBytes(normalizedContract)`.

## 10. Aggregate Digest
`ComputeAggregateDigest` binds `AggregateDigestVersion`, item count, and `(entrypointId, kind ["app" < "operation"], operationId, contractDigest)` sorted deterministically using length-prefixed SHA-256.

## 11. Strict Snapshot Validation
`LoadSnapshotDir` (`tools/internal/contracts/store.go`) rejects symlinked roots/subdirs/files, non-regular files, files > 4 MiB, > 10,000 files, invalid UTF-8, duplicate JSON keys (`jsontext.NewDecoder`), unknown JSON members (`json.RejectUnknownMembers(true)`), unsupported schema versions, digest mismatches, path-to-ID mismatches, missing `_app.json`, and unrecognized stray files.

## 12. Write & Delete Safety
`WriteSnapshotDir` confines I/O via `os.OpenRoot`, validates the entire `SnapshotSet` and existing directory before touching disk, skips identical files, writes via same-dir `temp + fsync + rename`, and deletes only verified obsolete GOort snapshots.

## 13. Semantic Change Events
`DiffSnapshotSets` (`tools/internal/contracts/diff.go`) emits deterministic sorted `ChangeEvent`s across App, Operation, recursive Schema IR fields/constraints/wireFormat/omission/privacy, ErrorSpec, Access/Permission, CSRF, and Reliability, plus `UNCLASSIFIED_CONTRACT_CHANGE` whenever `old.ContractDigest != new.ContractDigest` without a typed event.

## 14. Bidirectional API Compatibility
`tools/internal/contracts/compatibility.go` evaluates `OldClientToNewServer` and `NewClientToOldServer` independently with 4 states (`COMPATIBLE`, `BREAKING`, `POTENTIALLY_BREAKING`, `UNKNOWN`). `int64` bounds use exact `*int64` comparison without `float64` precision loss; `Permission` changes and unprovable cases emit `UNKNOWN` (never coerced to `COMPATIBLE`).

## 15. Rename & Namespace Move Candidates
`DetectRenameCandidates` (`tools/internal/contracts/rename.go`) detects `SUSPECTED_RENAME` and `SUSPECTED_NAMESPACE_MOVE` (flagging ambiguity) while strictly preserving `OPERATION_REMOVED` and `OPERATION_ADDED`.

## 16. Change Set Digest
`ComputeChangeSetDigest` binds `ChangeSetDigestVersion`, `DiffEngineVersion`, `BaselineDigest`, `CandidateDigest`, directional `Compatibility`, sorted `Changes`, and `RenameCandidates` via length-prefixed SHA-256.

## 17. CLI Specifications & Exit Codes
- `goort snapshot --check` (default read-only) / `--write` (explicit Fresh AGC write): Exit `0` (success), `1` (out-of-sync/bootstrap/invalid), `2` (arg/load error), `130` (cancelled).
- `goort diff --base=<dir> [--candidate=<dir>] [--entrypoint] [--operation]`: read-only, rejects Git refs, validates full sets before display filtering, returns `policyEvaluation: "NOT_RUN"`, Exit `0` even on `BREAKING`, Exit `1` on `INVALID`, Exit `2` on args/IO.

## 18. Registry Parity
Root runtime (`github.com/goort-dev/goort`) remains untouched with zero external dependencies; `tools/parity` and `tools/internal/schemaparity` continue to pass uncached `-race` verification.

## 19. Acceptance Matrix (Groups A–J)

| Group | Scope | Status | Evidence |
|---|---|---|---|
| **A** | P0c-3 Baseline, 3-Module Isolation, Runtime Zero Deps | **PASS** | `scripts/verify_p0c3.sh`, `scripts/verify_p0d1.sh` |
| **B** | Snapshot Schema, `AppID`/`OperationID` Validation, 0-Op App | **PASS** | `TestValidateIDsAndExplicitAppID` |
| **C** | Digests & Determinism (Reverse-Direction `ChangeSetDigest`) | **PASS** | `TestDiffPropertyInvariants` |
| **D** | Semantic Diff (App/Op/Schema/Error/Auth/Privacy/SRE) | **PASS** | `TestIndependentExpectedCompatibilityMatrix` |
| **E** | Bidirectional Compatibility & `int64` Exact Bounds | **PASS** | `TestIndependentExpectedCompatibilityMatrix` |
| **F** | Rename & Namespace Move (Non-Masking) | **PASS** | `TestRenameAndNamespaceMovePreservesRemoveAndAdd` |
| **G** | Snapshot File Safety (Dup Keys, Unknown Fields, Symlinks, Stray Files) | **PASS** | `TestSnapshotStoreSafetyAndCorruptionRejection` |
| **H** | CLI E2E (`snapshot --check/--write`, `diff`, Exit 0/1/2) | **PASS** | `TestCLI_SnapshotAndDiff_E2E` |
| **I** | Benchmarks (`LoadSnapshotDir`, `DiffSnapshotSets`, CLI `diff` E2E) | **PASS** | Section 21 below |
| **J** | `GOWORK=off` Isolation & Docs | **PASS** | `scripts/verify_p0d1.sh`, `docs/contracts/*` |

## 20. Property & Fuzz Testing
`FuzzValidateIDs` (52,931 execs), `FuzzCheckNoDuplicateJSONKeys` (181,748 execs), and `FuzzDiffSnapshotSets` (114,668 execs) all passed 3s fuzzing with 0 failures.

## 21. Performance Results
- `BenchmarkLoadSnapshotDir_Medium`: **2.56 ms/op**, `547.8 KB/op`, `4,861 allocs/op`
- `BenchmarkDiff_MediumNoChange`: **0.012 ms/op**, `24.4 KB/op`, `87 allocs/op`
- `BenchmarkDiff_Large300Routes`: **0.158 ms/op**, `302.8 KB/op`, `672 allocs/op`
- Built CLI `goort diff` E2E (Medium, 100 iters): p50 **11.55 ms**, Nearest Rank p95 **12.21 ms** (target <= 100 ms — **PASS**), `748 bytes`
- Built CLI `goort snapshot --check` (Medium, Fresh AGC, 10 iters): p50 **145.79 ms**, p95 **148.02 ms**, `40,397 bytes` across `26` files

## 22. Known Limitations
- `goort diff` compares snapshot directories only (no `--base=main` Git ref checkout in P0d-1).
- `os.OpenRoot` prevents path traversal and symlinked file reads inside the root, but cannot prevent TOCTOU if an attacker has concurrent write access to the underlying filesystem.
- Policy governance (`BLOCK`/`REVIEW`/`PASS`) is `NOT_RUN` until P0d-2.

## 23. P0d-2 Handoff
P0d-2 (Policy & Contract Ratchet) consumes `contracts.DiffResult` (`Changes`, `Compatibility`, `RenameCandidates`, `ChangeSetDigest`) to enforce the 4-axis Policy Engine without altering P0d-1 snapshot/diff semantics.

## 24. Independent Re-Verification
Run `./scripts/verify_p0d1.sh` (executes `GOWORK=off` across `.`, `adapters/otel`, and `tools` with `-race -count=1`, fuzz targets, and benchmarks).

## 25. Recommended Decision
**READY_FOR_INDEPENDENT_REVIEW**
