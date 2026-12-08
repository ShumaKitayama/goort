# P1a-3 Codex Independent Review Handoff

## 1. Commit & Tree Identity
- **Repository:** `https://github.com/ShumaKitayama/goort`
- **Branch:** `p1a-3/typescript-sdk-gen`
- **Baseline Commit (`main`):** `df5e75087f2a44833b69922cf4974147c07871a0`
- **Implementation Commit (verified clean code/tests):** `885ae99f701f449d72169503994477763a980574` (Tree: `e3341c8545277ed04a70b993efe7a53a60ad6049`)
- **Submission Commit (docs/evidence only):** recorded on `HEAD` after `885ae99f701f449d72169503994477763a980574` (diff is strictly `docs/adr/ADR-035...` and `docs/evidence/p1a3/...`).

## 2. Pinned External Toolchain Reproduction
```bash
mkdir -p /tmp/goort-p1a3-tools
cp tools/sdkgen/package.json tools/sdkgen/package-lock.json tools/sdkgen/config.json tools/sdkgen/generate.mjs /tmp/goort-p1a3-tools/
(cd /tmp/goort-p1a3-tools && npm ci --ignore-scripts)
# Expected lockfile SHA-256: aac4c625652073ea26217cddae1f1b41422b282d837d8e59f0df6ffdd4db98bc
# Installed versions: @hey-api/openapi-ts@0.99.0, typescript@6.0.3 (on Node v26.12.0)
```
(Installing in `/tmp/goort-p1a3-tools` keeps `tools/sdkgen/node_modules/.bin/*` symlinks out of the repo tree so `gate.ComputeTreeDigest` remains untouched.)

## 3. Key Implementation Files
- `tools/sdkgen/{package.json,package-lock.json,config.json,generate.mjs}` — Pinned `@hey-api/openapi-ts@0.99.0` + `typescript@6.0.3` generator & GOort Fetch runtime emitter
- `tools/internal/sdkgen/{types.go,runner.go,publish.go,generate.go}` — Fresh AGC, OAS 3.1.1 validation, `NodeRunner` (sanitized env, no shell/npm/npx), safe staged publish, `--check` drift detection, `goort-sdk.manifest.json`
- `tools/internal/cli/{gen.go,gen_sdk.go}` — `goort gen sdk` CLI (`--check`, `--format=text|json`, `--timeout`, `--toolchain-dir`)
- `examples/sdk-client/` — Minimal Go + TypeScript consumer example
- `tools/internal/sdkgen/{p1a3_acceptance_test.go,bench_test.go}` & `tools/internal/cli/gen_sdk_e2e_test.go` — 44-item acceptance, E2E, and benchmark suites
- `scripts/verify_p1a3.sh` — Full verification gate

## 4. One-Command Verification
```bash
git checkout 885ae99f701f449d72169503994477763a980574
GOORT_OASDIFF_BIN=/tmp/goort-p1a2-tools/oasdiff GOORT_SDKGEN_DIR=/tmp/goort-p1a3-tools ./scripts/verify_p1a3.sh
```

## 5. Known Boundaries
- `runtimeResponseValidation: "NOT_IMPLEMENTED"` (full runtime JSON schema decoding via Valibot/Zod is deferred to P1a-4).
- Local `Tier 0 (local_untrusted)` check only; `R05` and live GitHub `Trust Tier 1` remain out of scope.
