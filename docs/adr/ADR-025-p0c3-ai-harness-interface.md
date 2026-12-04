# ADR-025: GOort v0.1-P0c-3 — AI Harness Interface

- **Status:** Ready for Independent Review
- **Date:** 2026-12-05
- **Target:** `v0.1-P0c-3` — AI Harness Interface
- **Baseline Tag:** `v0.1-p0c2-baseline` (`e41096bc5b0153022d6243e2425f5c255ebecc59`)
- **Verification Log:** [v0.1-P0c3-verification.log](../evidence/v0.1-P0c3-verification.log)

---

## 1. Scope
P0c-3 delivers the developer and AI-agent interface over P0c-1/P0c-2 AGC: `goort` CLI (`check`, `graph`, `impact`, `explain`, `cache status|clear`, `version`, `help`), `goort-vet` (`go/analysis` + `unitchecker`), `Analysis Service`, versioned JSON Protocol (`0.1`), canonical `Rule Catalog`, static `Impact` analysis, and safe 256 MiB cache capacity management. Out of scope: MCP server, Contract Ratchet (`P0d`), OpenAPI/TS SDK (`P1a`), SSA/auto-fix, remote/LRU cache.

## 2. Execution Environment
- **OS / Arch / CPU:** `darwin/arm64`, Apple M1
- **Go:** `go version go1.27.4 darwin/arm64`
- **Root Module:** `github.com/goort-dev/goort` (zero external dependencies)
- **Tools Module:** `github.com/goort-dev/goort/tools` (`golang.org/x/tools v0.53.0`)
- **Versions:** AGC `0.1`, Schema IR `goort.schema/v1`, Protocol `0.1`, Rule Set `goort.rules/v1`, Cache `goort.agc.cache/v1`

## 3. P0c-2 Preservation & Re-Verification
`v0.1-p0c2-baseline` was preserved untouched at `e41096b`. `./scripts/verify_p0c2.sh` passed with exit code `0` across all 3 modules (`root`, `adapters/otel`, `tools`) before P0c-3 edits began.

## 4. Analysis Service Design
`tools/internal/agc/service.go` provides a stateless, read-only `Service` facade (`Check`, `Graph`, `Impact`, `Explain`, `CacheStatus`, `CacheClear`) propagating `context.Context` into `LimitedPackagesLoader.LoadContext` and `AnalyzeIncrementalContext`. Cancelled contexts never return `PASS` or write partial cache entries.

## 5. CLI Architecture
Implemented using Go standard library `flag` only (`tools/internal/cli/cli.go`, `tools/cmd/goort/main.go`), with zero external CLI dependencies. `stdout` emits pure deterministic JSON in `--format=json` / `--json` mode (zero ANSI codes or logs); errors go to `stderr`. `SIGINT`/`SIGTERM` maps to exit code `130`.

## 6. Command Specifications
- `goort check`: static verification of contracts, DTOs, auth declarations, `Sensitive[T]`, and `context` usage. Never runs `main()`/`init()`/handlers.
- `goort graph`: retrieves `all`, `contract`, `structure`, `evidence`, or single `(entrypointId, operationId)` with optional `--limit`.
- `goort impact`: static dependency impact for `operation:<id>`, `package:<pkg>`, or `type:<pkg.Type>`.
- `goort explain`: queries `Rule Catalog` (`<ruleId>` or `--all`).
- `goort cache status|clear` & `goort version` & `goort help`.

## 7. JSON Protocol (`protocolVersion: "0.1"`)
`tools/internal/protocol/protocol.go` defines `Envelope` (`protocolVersion`, `command`, `status`, `exitCode`, `scope`, `verification`, `diagnostics`, `data`, `execution`, `error`), serialized via `encoding/json/v2` with `json.Deterministic(true)`.

## 8. Exit Codes
- `0`: Completed with no `ERROR` diagnostics or mandatory `UNKNOWN`.
- `1`: `ERROR` diagnostic, mandatory `UNKNOWN`, or missing/ambiguous target or ruleId.
- `2`: Invalid flags/args, Go load/syntax/type error, or timeout.
- `130`: `SIGINT`/`SIGTERM` cancellation.

## 9. Evidence Model
`verification` explicitly separates `staticAnalysis` (`PASS|FAIL|ERROR|CANCELLED`) from `runtimeRegistryParity` (`NOT_RUN`) and `businessAuthorization` (`UNKNOWN`). Static `Exit 0` never claims runtime parity or business authorization proof.

## 10. Rule Catalog (`goort.rules/v1`)
`tools/internal/agc/catalog.go` unifies all 9 canonical rules (`GOORT-AGC-001..003`, `GOORT-AUTH-001..002`, `GOORT-PRIV-001..003`, `GOORT-REL-001`) across AGC, `goort check`, `goort explain`, and `goort-vet`.

## 11. Graph Retrieval & Output Limits
`Graph` supports `--projection=all|contract|structure|evidence`, `--entrypoint`, `--operation`, and `--limit`. Truncated responses report `totalCount`, `returnedCount`, `omittedCount`, `truncated: true`, and `nextHint`. Ambiguous `operationId` across multiple entrypoints fails with `GOORT-GRAPH-002` (Exit 1) listing candidate entrypoints.

## 12. Impact Analysis Scope
`tools/internal/agc/impact.go` computes static impact strictly from `CanonicalGraph` DTO `Dependencies`, `HandlerSymbol`, and `Packages.Imports` (cycle-safe BFS). Every result includes `unknownBoundaries` (`dynamic_dispatch`, `handler_internal_business_logic`) and `complete: false`.

## 13. `go/analysis` & `unitchecker` Integration
`tools/internal/analysis/analyzer.go` and `tools/cmd/goort-vet/main.go` integrate `unitchecker.Main` using `pass.Pkg`/`pass.Files`/`pass.TypesInfo` directly, without reloading dependency ASTs or writing cache/graph side effects.

## 14. Shared Rules with AGC
`goort-vet` calls `agc.AnalyzePackageLocal` (`tools/internal/agc/vet.go`), sharing the exact same `ExtractPackageSummary` rule evaluation as AGC for `GOORT-AGC-003`, `GOORT-AUTH-001`, `GOORT-PRIV-001..003`, and `GOORT-REL-001`. Global rules (`GOORT-AGC-001`, `GOORT-AGC-002`, `GOORT-AUTH-002`) remain AGC's responsibility.

## 15. Execution Report
`ExecutionReport` records `loader_name`, `cache_mode`, `fast_path_hit`, `packages_total`, `packages_reused`, `cache_hits`, `cache_misses`, `cache_bytes`, `cache_write_suppressed`, `cache_warning`, `retries`, and 8-phase timings (`phases`).

## 16. Cache Capacity Management
`DefaultMaxCacheBytes` is set to **256 MiB** (overridable via `--max-bytes` or `GOORT_CACHE_MAX_BYTES`). When `CacheStatus` reports `OverLimit`, new cache writes are suppressed (`cache_write_suppressed: true` + `cache_warning`) without auto-deleting entries or blocking analysis. `ClearCache` rejects empty/relative paths, path traversal, and symlinked `.goort` / `.goort/cache` / `.goort/cache/v1` directories.

## 17. Additional Cache & BuildContext Audits
`BuildContext` (`tools/internal/agc/buildcontext.go`) tracks `GOENV`, `go.work.sum`, `GOPACKAGESDRIVER`, `vendor/`/`-mod=vendor`, and local `replace` targets. `vendor/` and `GOPACKAGESDRIVER` fall back to fresh; local `replace` edits and file add/delete invalidate affected keys. `collectTypeDependencies` guards against recursive struct types.

## 18. AI Workflow Scenarios (Scenarios A–F)
Verified end-to-end with built `goort` and `goort-vet` binaries in `TestCLI_E2E_ScenariosAndProtocol` and `TestGoortVetMatchesAGC`: Understand (`graph`), Assess Impact (`impact`), Detect Violation (`check` -> `GOORT-PRIV-001`), Explain (`explain`), Recheck (`check` vs `--no-cache`), and Standard Go Integration (`go vet -vettool`).

## 19. Acceptance Matrix (Groups A–J)

| Group | Scope | Status | Evidence |
|---|---|---|---|
| **A** | Baseline Regression & Zero Runtime Deps | **PASS** | `scripts/verify_p0c2.sh`, `scripts/verify_p0c3.sh` |
| **B** | CLI Protocol, Exit 0/1/2, Stdout/Stderr, No ANSI | **PASS** | `TestCLI_E2E_ScenariosAndProtocol` |
| **C** | `goort check` (Clean, Violation, `--no-cache`, Parity `NOT_RUN`) | **PASS** | `TestCLI_E2E_ScenariosAndProtocol` |
| **D** | `goort graph` (Projections, Single Op, `--limit`, Missing Op) | **PASS** | `TestCLI_E2E_ScenariosAndProtocol` |
| **E** | `goort impact` (Type/Pkg/Op, Cycle-Safe, Unknown Boundaries) | **PASS** | `TestCLI_E2E_ScenariosAndProtocol` |
| **F** | `goort explain` (All 9 Rules, Unknown Rule Exit 1) | **PASS** | `TestCLI_E2E_ScenariosAndProtocol` |
| **G** | `goort-vet` (`unitchecker`, Alias/Generic/Sensitive, Parity) | **PASS** | `TestGoortVetMatchesAGC`, `TestCLI_E2E_ScenariosAndProtocol` |
| **H** | Cache Safety (256 MiB Cap, Symlink, Add/Del, `GOENV`, `vendor`, Cancel) | **PASS** | `TestCacheSafety_*` |
| **I** | CLI E2E Performance & JSON Output Sizes | **PASS** | Section 20 & 21 below |
| **J** | Module Isolation (`GOWORK=off`) & Docs | **PASS** | `scripts/verify_p0c3.sh`, `docs/cli/*` |

## 20. Built CLI E2E Performance
Measured by spawning pre-built `goort` / `goort-vet` processes on isolated temp workspaces (`Nearest Rank p95 = sorted[ceil(0.95*N)-1]`, `p50` median):

### Medium (`mediumapp`, 12 packages)
| Operation | N | p50 (ms) | p95 (ms) | Target p95 | Status |
|---|---:|---:|---:|---:|---|
| `check` (No-Change) | 100 | 13.52 | **16.86** | <= 250 ms | **PASS** |
| `check` (Single-Pkg Change) | 100 | 185.92 | **207.93** | <= 500 ms | **PASS** |
| `check` (`--no-cache` Fresh) | 10 | 140.62 | 144.09 | — | — |
| `graph` (all) | 100 | 14.01 | **15.41** | <= 100 ms | **PASS** |
| `graph` (single operation) | 100 | 13.69 | **14.21** | <= 100 ms | **PASS** |
| `impact` (shared DTO) | 100 | 13.78 | **14.27** | <= 150 ms | **PASS** |
| `explain` (single rule) | 100 | 6.71 | **7.17** | <= 50 ms | **PASS** |
| `goort-vet` | 5 | 140.98 | 1829.23 | — | Cold `go vet` action cache on iter 1 |

### Large (`largeapp`, 100 packages, 300 routes)
| Operation | N | p50 (ms) | p95 (ms) |
|---|---:|---:|---:|
| `check` (No-Change) | 100 | 20.19 | **21.08** |
| `check` (Single-Pkg Change) | 20 | 199.06 | **203.23** |
| `check` (`--no-cache` Fresh) | 5 | 208.55 | 230.30 |
| `graph` (all) | 20 | 21.19 | **23.46** |
| `graph` (single operation) | 100 | 20.22 | **20.92** |
| `impact` (shared DTO) | 20 | 20.28 | **20.66** |
| `explain` (single rule) | 100 | 6.88 | **7.31** |

*Note on ADR-024 quantile indexing:* ADR-024 used `int(float64(N-1) * 0.95)` in `agcbench` (which for `N=100` selects index 94 = 95th item, matching Nearest Rank `ceil(0.95*100)-1 = 94`; for `N=5` it selected index 3 whereas Nearest Rank selects index 4 = max). Past ADR-024 raw logs remain unmodified.

## 21. JSON Output Sizes
- **Medium:** Full Graph `35,132 B`, Contract `23,604 B`, Structure `11,388 B`, Evidence `2,921 B`, Single Operation `3,712 B`, Check Envelope `1,201 B`, Explain Rule `888 B`, Impact DTO `3,801 B`.
- **Large:** Full Graph `310,160 B`, Single Operation `1,342 B` (**231x smaller** than full Graph), Impact DTO `18,059 B`.

## 22. Known Limitations
- Local `goort` CLI build requires `cd tools && GOWORK=off go build` due to local `replace` in `tools/go.mod`.
- Static analysis does not execute `main()`/`init()` or prove handler-internal business authorization (`businessAuthorization: UNKNOWN`).
- Local `replace` targets > 500 Go files fall back to `fallback-fresh`.

## 23. P0d Handoff
P0d (Trust & Ratchet) can build directly on `agc.Service`, `protocol.Envelope` (`0.1`), and `ContractProjection.Digest()`, adding `BLOCK`/`REVIEW` severities and independent Outer Harness verification.

## 24. Independent Re-Verification
Run `./scripts/verify_p0c3.sh` (runs `GOWORK=off` across all 3 modules with `-race -count=1`) and `goort check --no-cache --format=json` to bypass local AGC cache.

## 25. Recommended Decision
**READY_FOR_INDEPENDENT_REVIEW**
