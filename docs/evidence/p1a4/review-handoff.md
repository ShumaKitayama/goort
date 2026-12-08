# P1a-4 Codex Independent Review Handoff

## 1. Commit & Tree Identity
- **Repository:** `https://github.com/ShumaKitayama/goort`
- **Branch:** `p1a-4/runtime-validated-sdk` (held open on PR before `main` merge per `AGENTS.md`)
- **Baseline Commit (`main`):** `b57e5c6c620047c387e8422ff5cd9b404e69a3fe`
- **Implementation Commit (verified clean code/tests):** `ea08eb5be10c58f617152296204e94980e742c43` (Tree: `721c83dde0c6d8bed0140ff8bd1cf66398458f38`)
- **Submission Commit (docs/evidence only):** recorded on `HEAD` after `ea08eb5be10c58f617152296204e94980e742c43` (diff is strictly `AGENTS.md`, `docs/rfc/v0.1-p1a4-runtime-validation-spec.md`, `docs/adr/ADR-036...`, and `docs/evidence/p1a4/...`).

## 2. Pinned External Toolchain Reproduction
```bash
mkdir -p /tmp/goort-p1a4-tools
cp tools/sdkgen/package.json tools/sdkgen/package-lock.json tools/sdkgen/config.json tools/sdkgen/generate.mjs /tmp/goort-p1a4-tools/
(cd /tmp/goort-p1a4-tools && npm ci --ignore-scripts)
# Installed versions: @hey-api/openapi-ts@0.99.0, typescript@6.0.3, valibot@1.6.0 (on Node v26.12.0)
```

## 3. Key Implementation Files
- `tools/sdkgen/{package.json,package-lock.json,config.json,generate.mjs}` — Pinned `@hey-api/openapi-ts@0.99.0` + `typescript@6.0.3` + `valibot@1.6.0` generator, `goort-validators.gen.ts` compiler, and bounded `goort-runtime.gen.ts`
- `tools/internal/sdkgen/{types.go,runner.go,generate.go,publish.go}` — Manifest v1 extended with `validatorBinding`, `validationCoverage`, `decoderPolicy`, `runtimeRequestValidation: ENFORCED`, `runtimeResponseValidation: ENFORCED`, and P1a-3 -> P1a-4 upgrade support
- `tools/internal/sdkgen/p1a4_acceptance_test.go` — 45-ID acceptance suite (including real loopback Go servers, `santhosh-tekuri/jsonschema/v6` oracle, headless Chrome `D06`, 4-way `E01`/`E02`, `E03`, `E05`)
- `scripts/verify_p1a4.sh` — Full 7-stage verification gate + `E07` fail-closed self-tests

## 4. One-Command Verification
```bash
git checkout ea08eb5be10c58f617152296204e94980e742c43
GOORT_OASDIFF_BIN=/tmp/goort-p1a2-tools/oasdiff GOORT_SDKGEN_DIR=/tmp/goort-p1a4-tools ./scripts/verify_p1a4.sh
```

## 5. Known Boundaries
- `decoderPolicy.duplicateJsonMembers: "UNCHECKED_NATIVE_JSON_PARSE"` (native `JSON.parse` overwrites duplicate keys on response; request bodies serialize without duplicates).
- `email` validation is marked `APPROXIMATE` (matches `internal/binding/validation.go:validateEmailString`).
- `BenchmarkSDKGen_Small` (`1.27–1.28 s/op`) does not meet the RFC `<= 1s` p95 hypothesis due to Fresh AGC + Node startup.
- `R05` and live GitHub `Trust Tier 1` remain out of scope.
