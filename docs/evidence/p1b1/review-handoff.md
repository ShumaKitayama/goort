# P1b-1 Independent Review Handoff

- **Target:** `v0.1-P1b-1` — Unified Verification Harness (`goort verify --fast` / `--full`)
- **ADR:** `docs/adr/ADR-037-p1b1-unified-verification-harness.md` (`Status: Ready for Independent Review`)
- **Specification:** `docs/rfc/v0.1-p1b1-unified-verification-harness-spec.md`
- **Baseline Commit:** `6dd4bc394775483bd46139bb050e6d68e58b8d8c` (Tree: `74691655f1f97b98b97e2815902b7139a4860df7`)
- **Implementation Commit:** `dd2f8077571516188624d3bcee05e57cfb73e4d3` (Tree: `6b438fc71977df4c5742d7d79f28d49cb6f7bd5f`)

## Independent Verification Reproduction Commands
```bash
# 1. Full 7-step verification suite (all 3 modules build/vet/test/race, 10 fuzz targets, all P1a-0..P1b-1 selected tests)
GOORT_OASDIFF_BIN=/tmp/goort-p1a2-tools/oasdiff \
GOORT_SDKGEN_DIR=/tmp/goort-p1a4-tools \
./scripts/verify_p1b1.sh

# 2. P1b-1 acceptance suite alone (43 IDs across Group A..F, including D07 pre-spawn stub tests)
cd tools && GOORT_OASDIFF_BIN=/tmp/goort-p1a2-tools/oasdiff GOORT_SDKGEN_DIR=/tmp/goort-p1a4-tools \
  GOWORK=off go test -mod=readonly -race -count=1 -v -run '^TestP1b1_' ./internal/verify ./internal/cli

# 3. P1b-1 Fast/Full latency & HTTP runtime benchmarks
GOWORK=off go test -mod=readonly -run='^$' -bench='^Benchmark(Health|CreateOrder)$' -benchmem -count=5 .
cd tools && GOORT_SDKGEN_DIR=/tmp/goort-p1a4-tools GOORT_RUN_PERF=1 \
  GOWORK=off go test -mod=readonly -count=1 -v -run '^TestP1b1_Perf_FastAndFull$' ./internal/verify
```

## Key Verification Highlights (Observed on `dd2f807`)
- **All 43 Acceptance IDs (A01–F08):** Verified `PASS` against `dd2f8077571516188624d3bcee05e57cfb73e4d3` (`verification-after.log`, `benchmark-after.log`).
- **Issue #21 Pre-Spawn Toolchain Approval (`D07`):** Verified via execution stubs that tampered `generate.mjs`, tampered installed dependency (`node_modules/valibot/dist/index.cjs`), and tampered TypeScript compiler body (`node_modules/typescript/lib/_tsc.js`) are all rejected before any `node`/`tsc` process is launched (`0` spawns), while approved pinned toolchain passes `PinnedNodeModulesTreeSHA256` (767 files).
- **Fast Mode Latency (`mediumapp`, N=20):** Unchanged median `29.67ms` / p95 `30.52ms` (`<= 250ms`), single-file edit median `178.37ms` / p95 `181.41ms` (`<= 500ms`).
- **Root HTTP Runtime (`-count=5`):** `BenchmarkHealth` `2285–2386 ns/op` (`<= 5µs`), `BenchmarkCreateOrder` `5775–6029 ns/op` (`<= 10µs`, 5/5 runs).
- **Runtime External Dependencies:** `GOWORK=off go list -m all` in root module = `github.com/ShumaKitayama/goort` (0 external dependencies).
