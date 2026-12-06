# P1a-0 Independent Review Handoff (Codex)

- **Target Repository:** `https://github.com/ShumaKitayama/goort`
- **Branch:** `p1a-0/contract-projection-preflight`
- **Baseline Commit:** `1082617438409297d4d79c0638537e65c0c91383` (Tree: `d92895dd6f476a5da463bf2c4b0e9cbfce373156`)
- **Verified Implementation Commit:** `9a39cbe9601ebdfaea6dde3765df20d11d516f51` (Tree: `be039c331540d6b4bebd06abb8c4a0c9b81f36dc`)
- **Status:** `Ready for Independent Review`

## 1. Evidence & Artifact Index

- ADR: [`docs/adr/ADR-032-p1a0-contract-projection-preflight.md`](../../adr/ADR-032-p1a0-contract-projection-preflight.md)
- Machine-readable Manifest: [`docs/evidence/p1a0/evidence-manifest.json`](./evidence-manifest.json)
- 44-item Acceptance Matrix: [`docs/evidence/p1a0/test-matrix.json`](./test-matrix.json)
- Logs:
  - [`docs/evidence/p1a0/verification-before.log`](./verification-before.log) (`sha256: 0d41a5b73a29a993d7046304799c830bd7574ac097a0cf3c023aed8dda35bda1`)
  - [`docs/evidence/p1a0/verification-after.log`](./verification-after.log) (`sha256: d5b4a85993486b6fdc25d312b736ee033a9231ef8ab2ef4076ed70587a75e1e8`)
  - [`docs/evidence/p1a0/benchmark-before.log`](./benchmark-before.log) (`sha256: 14724f5b186ca267c9057e2a1994f2c602868fcbba5fff7c776483c8049ada34`)
  - [`docs/evidence/p1a0/benchmark-after.log`](./benchmark-after.log) (`sha256: 832fca57f6d8b359e6c5246154d7ab002c6dcf007ec34e58c78242e33503c7b9`)

## 2. Key Implementation Files for Audit

- **R01:** `internal/schema/tags.go`, `internal/schema/reflect.go`, `tools/internal/schemaparity/extract.go`
- **R02:** `internal/binding/json.go`, `internal/binding/validation.go`, `tools/internal/contracts/compatibility.go`, `tools/internal/contracts/diff.go`
- **R03:** `internal/schema/sre.go`, `app.go`, `internal/binding/bind.go`, `tools/internal/agc/extractor.go`
- **R04:** `tools/internal/agc/incremental.go`, `tools/internal/agc/cache.go`
- **A01-extra:** `tools/internal/contracts/diff.go`
- **R06:** `scripts/verify_selected_tests.py`, `scripts/verify_p1a0.sh`

## 3. Acceptance Test Files

- `p1a0_acceptance_test.go` (`P1a0-A01..D06`, `BenchmarkCreateOrderConstrained`)
- `tools/internal/contracts/p1a0_r02_test.go` (`P1a0-C08..C09`)
- `tools/internal/agc/p1a0_r04_test.go` (`P1a0-E01..F02`)
- `tools/internal/agc/p1a0_r01_r03_test.go` (`P1a0-A03/B01/D01` AGC)
- `tools/internal/policy/p1a0_a01extra_test.go` (`P1a0-G01..G03`)

## 4. Clean-Environment Verification Commands for Codex

```sh
# 1. Confirm zero non-doc diff between implementationCommit and submission HEAD
git diff 9a39cbe9601ebdfaea6dde3765df20d11d516f51..HEAD -- . ':!docs/'

# 2. Run full P1a-0 verification suite (gofmt, zero-dep, build, vet, test, race, 10 fuzz, R06 selector)
./scripts/verify_p1a0.sh

# 3. Run HTTP & AGC benchmarks
GOWORK=off go test -mod=readonly -run=^$ -bench='^Benchmark(Health|CreateOrder|CreateOrderConstrained)$' -benchmem -count=5 .
(cd tools && GOWORK=off go test -mod=readonly -run=^$ -bench='^BenchmarkAGC_' -benchmem -count=3 ./internal/agc)
```

## 5. Review Request

Please perform a read-only independent review and separately determine:
1. Whether **P1a-0** meets all acceptance criteria (`R01–R04`, `A01-extra`, `R06`, `P1a0-A01..I03`).
2. Whether **P1a-1** (OpenAPI 3.1 generation) is cleared to proceed after Owner acceptance.

*(R05 and Trust Tier 1 remain explicitly out of scope and unresolved.)*
