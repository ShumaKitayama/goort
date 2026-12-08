# ADR-035: P1a-3 Deterministic TypeScript SDK Generation & Typed Fetch Client

- **Status:** Ready for Independent Review
- **Date:** 2026-12-08
- **Phase:** P1a-3 (Deterministic TypeScript SDK Generation & Typed Fetch Client)
- **Baseline Commit:** `9fa9830c46ca75be62a5c416c0ccba325a12cbd5`
- **Implementation Commit:** `a644ab744c778ed8ecbf57375b0e600370535068` (Tree: `e3b9312d3fa2ed180e73ade98046d6616f68bb58`)
- **Verification Environment:** `go version go1.27.4 darwin/arm64`, `node v26.12.0`, `npm 11.20.0`, Apple M1 (8 CPUs)
- **Pinned External Toolchain:** `@hey-api/openapi-ts@0.99.0` (MIT) + `typescript@6.0.3` (Apache-2.0), lockfile SHA-256 `aac4c625652073ea26217cddae1f1b41422b282d837d8e59f0df6ffdd4db98bc`
- **Repository:** `https://github.com/ShumaKitayama/goort`

---

## 1. Context & Architecture

P1a-3 converts GOort's Go route declarations into a deterministic, strict TypeScript SDK via **Fresh AGC (`NoCache: true`) -> existing OpenAPI 3.1.1 Projector (`openapi.Project`) -> offline OAS 3.1.1 & external-ref validation -> pinned `@hey-api/openapi-ts@0.99.0` -> safe staged publish**.

- Root `go.mod` retains **zero external dependencies** (`github.com/ShumaKitayama/goort`), and `go build` does not require Node.js.
- The pinned Node toolchain is installed outside the repo tree (e.g., `/tmp/goort-p1a3-tools`) so `node_modules/.bin/*` symlinks never pollute `gate.ComputeTreeDigest`.

## 2. P1a-3a Generator Spike & Conditional Go Decision

- **TypeScript 6.0.3 vs 7.0.2:** `typescript@7.0.2` failed with `TypeError: Cannot read properties of undefined (reading 'AnyKeyword')`; pinning `typescript@6.0.3` (matching Hey API's `devDependencies`) resolved this cleanly.
- **Conditional Go (`goort-heyapi-ts-v1`):** `@hey-api/typescript` accurately generates `int64` as `string`, `anyOf` nullable as `T | null`, `omitzero` as optional, `204` as `void`, `200 {}` as `{ [key: string]: unknown }`, and `oneOf`/`allOf` Problem Details unions. Because `@hey-api/client-fetch` failed `--exactOptionalPropertyTypes: true` and lacked GOort's error/transport classification, `tools/sdkgen/generate.mjs` pairs `@hey-api/typescript` with a minimal zero-dependency `goort-runtime.gen.ts` + `sdk.gen.ts` derived from the same OpenAPI 3.1.1 JSON, compiling with **0 errors** under `tsc --noEmit --strict --exactOptionalPropertyTypes`.

## 3. CLI, Safety Boundaries & Error Classification

- `goort gen sdk` supports `--dir`, `--entrypoint`, `--out` (mandatory, `--out=-` rejected), `--check` (read-only byte-for-byte drift check), `--auth-scheme`/`--auth-cookie-name`, `--timeout` (default `2m`, rejects `<= 0`), `--toolchain-dir`, and `--format=text|json`.
- `goort-runtime.gen.ts` returns `GoortResult<TData, TKnownProblem>` distinguishing `success`, `known_problem` (supporting both `type.const` and `type.enum` Problem Details schemas, including tenant `400 VALIDATION_FAILED`), `unknown_problem`, `decode_error`, `transport_error`, and `aborted` (`AbortSignal`, including aborting while reading an error response body), enforces `credentials: 'same-origin'`, `redirect: 'manual'`, path segment sanitization, CR/LF header rejection, zero `Authorization` on public routes, and error redaction per §8.3 (omitting `headers` from all error results and redacting `getBearerToken` / request-setup exceptions). Bidirectional compatibility is verified in real loopback HTTP E2E tests (`C09`: old SDK accepts new optional output fields; new SDK sending extra body fields is rejected by old server with `400 INVALID_JSON`).
- `runtimeResponseValidation` is explicitly marked `"NOT_IMPLEMENTED"` in `goort-sdk.manifest.json` and CLI reports; full runtime schema validation is deferred to P1a-4.

## 4. Verification & Performance Summary

All checks were executed on clean `implementationCommit` (`a644ab744c778ed8ecbf57375b0e600370535068`):
- `./scripts/verify_p1a3.sh` -> **PASS (exit 0)**: `gofmt`, zero root deps, 3-module `build`/`vet`/`test`/`-race`, all 10 fuzz targets (3s each), P1a-0/1/2/3 fail-closed selected tests (`44/44` P1a-3 IDs PASS), and `E02` negative self-tests.
- **Benchmarks (`benchmark-after.log`, Apple M1, Go 1.27.4, 3 runs):**
  - `BenchmarkHealth-8`: `3627–5111 ns/op` (baseline `3686–3696 ns/op`)
  - `BenchmarkCreateOrder-8`: `8960–9153 ns/op` (baseline `9377–9652 ns/op`)
  - `BenchmarkProjector_Small-8`: `689.9–700.3 µs/op`
  - `BenchmarkOpenAPICompat_Small-8`: `605.1–625.2 ms/op`
  - `BenchmarkSDKGen_Small-8`: `1.25–1.48 s/op`, `Medium-8`: `1.26–1.31 s/op`, `Large-8`: `1.34 s/op` (dominated by Fresh AGC + Node subprocess startup).

## 5. Open Items & Handoff to P1a-4

- **P1a-4:** Runtime response/request schema validation (Valibot/Zod), `int64` range/format runtime checks, adversarial wire coverage.
- **Separate tracks:** `R05` (`go install` distribution) and live GitHub `Trust Tier 1` remain open.
