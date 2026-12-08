# ADR-034: P1a-2 Bidirectional OpenAPI Compatibility & Contract Ratchet Integration

- **Status:** Ready for Independent Review
- **Date:** 2026-12-08
- **Phase:** P1a-2 (Bidirectional OpenAPI Compatibility & Contract Ratchet Integration)
- **Baseline Commit:** `62dd2a4cc4bf7b0df2068e5b48e8cdecc892b6b4` (Tree: `f7ae465ce780f8fa4e92e944fb6b6c1d87afc1a8`)
- **Prior PR #8 Merge Base:** `e0c956ca0a311e8c944ca2d4bcb5aaea4bc1f234`
- **Prior PR #9 Merge Base:** `ecf08e2914ae46d3a15dc7f70d9412ac81460d17`
- **Prior PR #10 Merge Base:** `45cd3cd0ee230665573451dce26262178c24d1f3`
- **Implementation Commit (Rev 4):** `d3df6e1be2d99a3a9887897d0636818ea6a12d61` (Tree: `3ca92c70e516eb0fb719641a9fc754008dc33d2b`)
- **Verification Environment:** `go version go1.27.4 darwin/arm64`, Apple M1 (8 CPUs), `Darwin 27.2.0 arm64`
- **Pinned External Tool:** `oasdiff v1.42.0` (`Apache-2.0`, SHA-256 `c76cdd3f75b2c3d87683538e113dc3a20018e83015efcfcff151d5330cd33a40`, installed to `/tmp/goort-p1a2-tools/oasdiff`)
- **Repository:** `https://github.com/ShumaKitayama/goort`

---

## 1. Context & Scope

P1a-2 integrates pinned external `oasdiff v1.42.0` with GOort's **Fresh AGC** (`NoCache: true`), deterministic OpenAPI 3.1.1 projection (`openapi.Project`), and full-repository **Contract Ratchet** (`contracts` + `policy`) via `tools/internal/openapicompat` and `goort diff openapi`.

### In Scope
- `tools/internal/openapi/oas311_validate.go`: shared offline OAS 3.1.1 meta-schema validation (`github.com/santhosh-tekuri/jsonschema/v6 v6.0.3`, embedded `testdata/oas311-schema.json`) and strict no-external-ref (`$ref`, `$dynamicRef`, `$id`) validation.
- `tools/internal/openapicompat/` (`types.go`, `runner.go`, `compare.go`): safe `oasdiff` execution boundary, bidirectional (`base -> candidate` and `candidate -> base`) comparison, full-repo Ratchet + OpenAPI decision synthesis, and deterministic `goort.openapi-compat/v1` reporting.
- `tools/internal/cli/diff_openapi.go` & `tools/internal/cli/snapshot_diff.go`: `goort diff openapi` CLI subcommand (`report` vs `--check`, `backward` vs `rolling`, `--format=text|json`).
- `scripts/verify_p1a2.sh` and acceptance/E2E/benchmark suites (`P1a2-A01..E05`).

### Out of Scope / Unchanged
- TypeScript SDK generation (`P1a-3+`), `R05`, and live GitHub `Trust Tier 1` settings remain out of scope.
- Core runtime and `go.mod` were **not modified**; root `go.mod` retains **zero external dependencies** (`github.com/ShumaKitayama/goort`).

---

## 2. Architecture & Design Decisions

### 2.1 Trusted Fresh Inputs & Concurrent Mutation Detection
- Both `--base-dir` and `--dir` are independently loaded via **Fresh AGC** (`NoCache: true`) with identical `Patterns` and `BuildFlags`. Committed handwritten OpenAPI files and `.goort/cache` are never used or modified.
- Source trees (`.go`, `go.mod`, `go.sum`) are fingerprinted before and after analysis; any concurrent modification during comparison forces `INVALID`.

### 2.2 Pinned `oasdiff v1.42.0` Security Boundary
- `ExecRunner` requires an explicit binary path (`--oasdiff-bin` or `GOORT_OASDIFF_BIN`), rejects symlinks/directories, enforces mandatory SHA-256 verification in **all modes** (both report mode and `--check` mode via `--oasdiff-sha256` / `GOORT_OASDIFF_SHA256`) before running `oasdiff`, verifies **exact** `--version` equality (`oasdiff version 1.42.0`), executes via `exec.CommandContext` with an argument slice (no shell), applies finite default timeouts (`DefaultCmdTimeout = 30s` per tool call, `2m` overall CLI/Compare default) while rejecting non-positive `--timeout` values (e.g. `-1s`, `0s`) with exit `2`, isolates `0700` temp directories, uses a sanitized environment (`PATH=/usr/bin:/bin`, `HOME`, `TMPDIR`, `LC_ALL=C`, `NO_COLOR=1` — zero inherited secrets), enforces `--allow-external-refs=false`, caps stdout/stderr at `16 MiB`, and rejects empty stdout, corrupt JSON, or non-`{0,1}` exit codes (`102`, `123`, etc.) as `INVALID`.

### 2.3 Full-Repo Ratchet + Single-App OpenAPI Synthesis
- `--check` mode **rejects narrowed package patterns** (requiring full-module `./...`), guaranteeing `contracts.SnapshotSet`, `contracts.DiffSnapshotSets`, and `policy.Evaluate` always run across **all** Apps in both repositories before selecting `--entrypoint` for OpenAPI projection. Unselected App `BLOCK`s (e.g., removing `/invoice` in `billing` while checking `--entrypoint=stable`) cannot be bypassed.
- If an App is added, deleted, or renamed (present on only one side), no empty OpenAPI spec is fabricated; `directions.forward` / `directions.reverse` report `NOT_APPLICABLE` (`NOT_RUN`), and `LocalDecision` is `REVIEW` (or `BLOCK` from Ratchet).
- Decision synthesis (§7.2):
  - Tool/Graph/OAS/Snapshot/`--check` mismatch/concurrent-edit failure -> `INVALID` (exit `1`).
  - Ratchet `BLOCK`, or `forward` `ERR`, or (`rolling` + `reverse` `ERR`) -> `BLOCK` (report exit `0`, check exit `1`).
  - Ratchet `REVIEW`, auth option change, `UNKNOWN` severity, or `NOT_APPLICABLE` App presence -> `REVIEW` (report exit `0`, check exit `1`).
  - Otherwise -> `PASS` (exit `0`).
- Report mode without snapshots records `baselineVerification: "SOURCE_ONLY_UNVERIFIED"` and `verification.trustTier: "Tier 0 (local_untrusted)"`.

---

## 3. Verification & Performance Summary

All checks were executed on clean `implementationCommit` (`d3df6e1be2d99a3a9887897d0636818ea6a12d61`):
- `./scripts/verify_p1a2.sh` -> **PASS (exit 0)**:
  - `gofmt -l .`: clean
  - Root `GOWORK=off go list -m all`: `github.com/ShumaKitayama/goort`
  - 3-module `build`/`vet`/`test`/`-race` (`-mod=readonly`), all 10 fuzz targets (3s each), P1a-0 + P1a-1 + P1a-2 fail-closed selected tests, and `E02` negative self-tests: all PASS.
- **Real Wire Parity (`TestP1a2_C01_to_C12_DirectionalAndRealWireParity`)**: Compiled and ran old & new loopback TCP HTTP servers verifying `NewClient (optional Note) -> OldServer` returns `400` (strict body rejection), `NewClient (min=0) -> OldServer (min=1)` returns `400`, `OldClient -> NewServer` with `int64` `9007199254740993` returns `200`, `409` declared errors, and `protected -> public` yields Ratchet `BLOCK`.
- **Benchmarks (`benchmark-after.log`, Apple M1, Go 1.27.4)**:
  - HTTP hot path unchanged: `BenchmarkHealth-8` `3580–3648 ns/op` (≤5 µs/op), `BenchmarkCreateOrder-8` `9100–9592 ns/op` (≤10 µs/op).
  - Projector (`BenchmarkProjector_*`, 5 runs): Small `680–704 µs/op`, Medium `4.45–5.65 ms/op`, Large `20.23–21.51 ms/op`.
  - AGC Fresh (`BenchmarkAGC_*`, 3 runs): SmallFresh `0.84–1.01 s/op`, MediumFresh `0.95–1.01 s/op`.
  - `BenchmarkOpenAPICompat_*` (3 runs, includes Fresh AGC x2 + Projection x2 + OAS 3.1.1 validation x2 + oasdiff x2 + Ratchet): Small (3 routes) `588.8–623.0 ms/op`, Medium (15 routes) `654.7–662.5 ms/op`, Large (50 routes) `837.2–855.9 ms/op`.

---

## 4. Handoff to P1a-3 & Open Items
- **P1a-3 (TypeScript SDK generation):** Will consume P1a-1 OpenAPI 3.1.1 documents and P1a-2 directional compatibility semantics (`x-goort-int64-range`, `oneOf` Problem Details, `omitzero` vs `nullable`).
- **Open items (unchanged):** `R05` (`go install` distribution), live GitHub `Trust Tier 1` repository settings, and P1a-4+ runtime response validation remain open.
