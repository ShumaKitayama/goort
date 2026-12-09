# P1b-1 Independent Review Handoff

- **Target:** `v0.1-P1b-1` — Unified Verification Harness (`goort verify --fast` / `--full`)
- **ADR:** `docs/adr/ADR-037-p1b1-unified-verification-harness.md` (`Status: Ready for Independent Review`)
- **Specification:** `docs/rfc/v0.1-p1b1-unified-verification-harness-spec.md`
- **Baseline Commit:** `6dd4bc394775483bd46139bb050e6d68e58b8d8c` (Tree: `74691655f1f97b98b97e2815902b7139a4860df7`)
- **Implementation Commit:** `dd03c6dcd889f76815ce152ee3e84f18024cc34d` (Tree: `7919f9fbbaffc769cd3ad3880d5eb73ce3175a49`)

## Independent Verification Reproduction Commands
```bash
# 1. Full 7-step verification suite (all 3 modules build/vet/test/race, 10 fuzz targets, all P1a-0..P1b-1 selected tests)
GOORT_OASDIFF_BIN=/tmp/goort-p1a2-tools/oasdiff \
GOORT_SDKGEN_DIR=/tmp/goort-p1a4-tools \
./scripts/verify_p1b1.sh

# 2. P1b-1 acceptance suite alone (43 IDs across Group A..F)
cd tools && GOORT_OASDIFF_BIN=/tmp/goort-p1a2-tools/oasdiff GOORT_SDKGEN_DIR=/tmp/goort-p1a4-tools \
  GOWORK=off go test -mod=readonly -race -count=1 -v -run '^TestP1b1_' ./internal/verify ./internal/cli

# 3. P1b-1 Fast/Full latency & HTTP runtime benchmarks
GOWORK=off go test -mod=readonly -run='^$' -bench='^Benchmark(Health|CreateOrder)$' -benchmem -count=5 .
cd tools && GOORT_SDKGEN_DIR=/tmp/goort-p1a4-tools GOORT_RUN_PERF=1 \
  GOWORK=off go test -mod=readonly -count=1 -v -run '^TestP1b1_Perf_FastAndFull$' ./internal/verify
```

## Key Verification Highlights
- **All 43 Acceptance IDs (A01–F08):** Verified `PASS` against `dd03c6dcd889f76815ce152ee0e593368bbf0677` (`verification-after.log`, `benchmark-after.log`).
- **Fast Mode Latency (`mediumapp`, N=20):** Unchanged median `45.13ms` / p95 `46.29ms` (`<= 250ms`), single-file edit median `254.39ms` / p95 `337.18ms` (`<= 500ms`).
- **Root HTTP Runtime (`-count=5`):** `BenchmarkHealth` `3601–3686 ns/op` (`<= 5µs`), `BenchmarkCreateOrder` `9055–12195 ns/op` (3/5 runs `<= 10.14µs`, 2/5 runs `9.055–9.478µs <= 10µs`).
- **Runtime External Dependencies:** `GOWORK=off go list -m all` in root module = `github.com/ShumaKitayama/goort` (0 external dependencies).
