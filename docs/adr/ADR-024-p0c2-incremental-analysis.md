# ADR-024: GOort v0.1-P0c-2 — Incremental Analysis Engine

- **Status:** Accepted / Implemented
- **Date:** 2026-12-05
- **Target:** `v0.1-P0c-2` — Incremental Analysis Engine
- **Baseline Tag:** `v0.1-p0c1-baseline` (`401ceba140d883037a19c92fd0091494b3574962`)
- **Supersedes / Extends:** [ADR-023](ADR-023-p0c1-agc-correctness.md)
- **Verification Log:** [v0.1-P0c2-verification.log](../evidence/v0.1-P0c2-verification.log)

---

## 1. Decision Summary

P0c-2 introduces an incremental, Merkle-cached Application Graph Compiler (AGC) engine on top of the P0c-1 Fresh Reference oracle without altering root runtime dependencies (`github.com/goort-dev/goort` remains 100% zero external dependencies).

Key architectural decisions:
1. **Primary Loader:** Adopt **Candidate A (`LimitedPackagesLoader`)**, which omits `packages.NeedDeps` so `go/packages` uses compiler export data (`gcexportdata`) for transitive/stdlib dependencies while still handling Go build tags, modules, and workspaces natively.
2. **Normalized `PackageSummary` IR:** Extract per-package, JSON-serializable summaries (`ExportDigest`, `SummaryDigest`, `Builders`, `RouteProviders`, `Entrypoints`, `Diagnostics`) containing zero AST nodes, `types.Type`, `reflect.Value`, compiler pointers, or secrets.
3. **Merkle Cache & No-Change Fast Path:** Persist length-prefixed SHA-256 keyed entries under `.goort/cache/v1/{packages,graphs,manifests}/` using deterministic JSON (`encoding/json/v2` with `json.Deterministic(true)`) and atomic `temp + fsync + rename` writes. When workspace inputs and `BuildContext` match the `WorkspaceManifest`, AGC serves the finalized `CanonicalGraph` directly in **1.68 ms p95 (Medium)** / **12.14 ms p95 (Large)** without invoking `go/packages`.
4. **Soundness & In-Flight Safety:** Every cache entry is validated against schema version, key, and payload `EntryDigest`; corrupt/stale entries degrade cleanly to cache misses. Pre/post-analysis SHA-256 checks (`filesMutatedInFlight`) discard mid-analysis mutations and retry up to `MaxRetries` (default 3) before returning `ErrInFlightMutation` (`RETRY_ENVIRONMENT`).

---

## 2. P0c-1 Fresh Baseline & Bottleneck Profile

CPU and memory profiling of `BenchmarkAGC_MediumFresh` (`tools/internal/agc`, `go1.27.4 darwin/arm64`, Apple M1):
- **Baseline:** `589.00 ms/op`, `618,508,928 B/op` (~618.5 MB), `6,564,393 allocs/op`
- **Bottlenecks (`pprof`):**
  - `go/types.(*Checker).Files` / `packages.(*loader).loadPackage`: **30.40% CPU**, **72.32% alloc_space** (2115.90 MB / 2925.69 MB total)
  - `go/types.(*Checker).recordTypeAndValue`: **31.69% flat alloc_space** (927.26 MB)
  - `go/parser.ParseFile`: **20.00% CPU**, **24.30% alloc_space** (710.91 MB)
  - GC & memory zeroing (`runtime.memclrNoHeapPointers`, `runtime.madvise`, `runtime.gcBgMarkWorker`): **~42% CPU**
- **Root Cause:** `FreshPackagesLoader` sets `packages.NeedDeps | packages.NeedTypes | packages.NeedSyntax | packages.NeedTypesInfo`, forcing `go/packages` to parse and type-check the entire transitive stdlib and dependency graph from source on every run.

---

## 3. Loader Comparison & Selection Rationale

All three loaders were benchmarked on `tools/testdata/mediumapp` (`-benchtime=5x`) and verified for byte-exact `AnalysisResult` JSON parity on `smallapp` and `mediumapp` (`TestLoaderCandidatesParity`):

| Loader | Strategy | Medium Mean Latency | B/op | allocs/op | Parity |
|---|---|---:|---:|---:|---|
| **Reference** (`FreshPackagesLoader`) | `go/packages` with `NeedDeps` | 554.05 ms | 618.37 MB | 6,564,547 | Baseline |
| **Candidate A** (`LimitedPackagesLoader`) | `go/packages` without `NeedDeps` | **127.13 ms** | **8.03 MB** | **66,691** | **PASS (Byte-Exact)** |
| **Candidate B** (`ExportDataLoader`) | `go list -json -compiled -export -deps` + `go/parser` + `go/types` + `gcexportdata` | 142.60 ms | 30.87 MB | 181,181 | PASS (Byte-Exact) |

**Selection:** **Candidate A (`LimitedPackagesLoader`)** is selected as the primary loader for `Fresh` / targeted re-analysis because it is 4.4x faster and allocates 77x less memory than Reference, outperforms Candidate B (127.13 ms / 8.03 MB vs 142.60 ms / 30.87 MB), and delegates build-flag/CGO/overlay edge cases to `go/packages`. Candidate B remains available in `tools/internal/agc/loader_candidates.go` for comparative auditing.

---

## 4. Architecture & Implementation

| Component | File | Responsibility |
|---|---|---|
| Execution Report | `tools/internal/agc/report.go` | `ExecutionReport`, `PhaseTimings` (8 phases + total) |
| Build Context | `tools/internal/agc/buildcontext.go` | `ResolveBuildContext`, `Cacheable()` (rejects `-overlay`, `-toolexec`, `-modfile`, external `GOWORK`), length-prefixed SHA-256 `Digest()` |
| Candidate Loaders | `tools/internal/agc/loader_candidates.go` | `LimitedPackagesLoader` (Candidate A), `ExportDataLoader` (Candidate B) |
| PackageSummary IR | `tools/internal/agc/summary.go` | `PackageSummary`, `ComputeExportDigest`, `ExtractPackageSummary`, `AggregateSummaries` |
| Merkle Cache | `tools/internal/agc/cache.go` | `.goort/cache/v1/{packages,graphs,manifests}/`, `writeAtomicJSON`, digest/corruption verification, `ClearCache`, `CacheSizeBytes` |
| Incremental Engine | `tools/internal/agc/incremental.go` | `AnalyzeIncremental`, No-Change Fast Path, `NoCache`, `tryTargetedIncremental`, `filesMutatedInFlight` |
| Large Fixture | `tools/testdata/largeapp/` | 100 packages (`shared/types`, `shared/dto`, `pkg/domain01..95`, `cmd/app1..3`), 300 routes, 3 Apps |
| Benchmark Runner | `tools/cmd/agcbench/main.go` | Internal 7-scenario E2E wall-clock, `MemStats`, `Getrusage`, phase, and cache-size runner |

---

## 5. 7-Scenario Performance Results

Measured with `tools/cmd/agcbench` on `darwin/arm64` (Apple M1) using isolated temporary workspaces:

### Medium Fixture (`tools/testdata/mediumapp`, 12 packages)

| Scenario | Iters | p50 (ms) | p95 (ms) | min (ms) | max (ms) | B/op | allocs/op | Cache (B) |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| `cold` | 5 | 195.96 | 197.21 | 192.01 | 359.22 | 9,953,265 | 70,200 | 141,464 |
| `warm-fresh` (Reference) | 5 | 576.25 | 590.27 | 567.29 | 681.27 | 618,604,531 | 6,564,333 | 0 |
| `no-change` (Fast Path) | 100 | **1.21** | **1.68** | 1.08 | 21.59 | 449,435 | 1,712 | 141,488 |
| `single-pkg` | 100 | **182.01** | **248.24** | 168.19 | 407.80 | 8,457,826 | 60,167 | 762,088 |
| `shared-dto` | 100 | 503.51 | 740.10 | 463.13 | 1017.73 | 15,511,596 | 110,293 | 13,096,288 |
| `build-ctx` | 20 | 194.04 | 203.58 | 188.52 | 204.70 | 9,942,074 | 70,621 | 2,972,508 |
| `cached-graph` | 100 | **1.18** | **1.53** | 1.03 | 1.97 | 476,022 | 1,712 | 141,488 |

**Provisional Medium Targets Check:**
- `no-change` p95 <= 250 ms: **1.68 ms** (**PASS**, 148x margin)
- `single-pkg` p95 <= 500 ms: **248.24 ms** (**PASS**, 2.0x margin)
- `cached-graph` p95 <= 100 ms: **1.53 ms** (**PASS**, 65x margin)
- `single-pkg` allocs <= 100 MB: **8.46 MB** (**PASS**, 11.8x margin)
- False passes: **0** (**PASS**)

### Large Synthetic Fixture (`tools/testdata/largeapp`, 100 packages, 300 routes, 3 Apps)

| Scenario | Iters | p50 (ms) | p95 (ms) | min (ms) | max (ms) | B/op | allocs/op | Peak RSS | Cache (B) |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| `cold` | 5 | 680.77 | 708.90 | 626.46 | 2502.66 | 34,630,158 | 197,587 | 37.7 MB | 1,261,818 |
| `warm-fresh` (Reference) | 5 | 725.28 | 745.06 | 677.25 | 771.76 | 627,875,478 | 6,670,557 | 526.9 MB | 0 |
| `no-change` (Fast Path) | 100 | **8.40** | **12.14** | 6.96 | 15.96 | 5,026,188 | 11,960 | 34.1 MB | 1,261,818 |
| `single-pkg` | 20 | **199.95** | **260.73** | 190.24 | 266.92 | 16,911,642 | 78,331 | 34.9 MB | 1,353,378 |
| `shared-dto` | 5 | 2032.32 | 2034.79 | 1984.04 | 2048.31 | 43,951,025 | 266,359 | 38.1 MB | 7,098,508 |
| `build-ctx` | 5 | 659.48 | 662.50 | 648.55 | 697.30 | 34,733,982 | 198,832 | 38.3 MB | 7,571,218 |
| `cached-graph` | 100 | **8.48** | **10.67** | 7.24 | 12.82 | 4,879,908 | 11,960 | 34.3 MB | 1,261,618 |

---

## 6. Acceptance Matrix (Groups A–H)

| Group | Scope | Status | Evidence |
|---|---|---|---|
| **A** | P0c-1 Baseline Preservation & 3-Module Uncached Health | **PASS** | `v0.1-p0c1-baseline` (`401ceba`), `scripts/verify_p0c2.sh` |
| **B** | 3-Way Parity (`Reference` vs `NoCache` vs `Incremental`) on Small/Medium/Large | **PASS** | `TestIncrementalThreeWayParity_Fixtures` |
| **C** | Mutation & Invalidation (Contract, Shared DTO, BuildFlags, Comment-only, Corrupt Cache) | **PASS** | `TestIncrementalMutationsAndInvalidation`, `TestIncrementalCacheCorruptionRecovery` |
| **D** | Concurrency, In-Flight Mutation Detection, Unsupported BuildContext Fallback | **PASS** | `TestIncrementalConcurrentAndFallback` |
| **E** | `PackageSummary` IR Purity (no AST/`types.Type`/pointers/secrets) | **PASS** | `TestIncrementalConcurrentAndFallback` |
| **F** | Root Module Zero External Dependencies (`GOWORK=off go list -m all`) | **PASS** | `scripts/verify_p0c2.sh` |
| **G** | 7-Scenario Performance Measurements & Medium Targets | **PASS** | `tools/cmd/agcbench` results above |
| **H** | Reproducible Verification Script & Evidence Log | **PASS** | `scripts/verify_p0c2.sh`, `docs/evidence/v0.1-P0c2-verification.log` |

---

## 7. P0c-3 Handoff

Ready for P0c-3 (`cmd/goort` CLI, `unitchecker`, MCP interface):
- `agc.AnalyzeIncremental(dir, patterns, buildFlags, agc.IncrementalOptions{...}) (agc.AnalysisResult, agc.ExecutionReport)`
- `agc.ClearCache(workspaceRoot)` and `agc.CacheSizeBytes(workspaceRoot)`
- `agc.ErrInFlightMutation` (`RETRY_ENVIRONMENT`)
