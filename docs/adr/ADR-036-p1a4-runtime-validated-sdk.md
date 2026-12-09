# ADR-036: P1a-4 Runtime-Validated TypeScript SDK & Adversarial Wire Compatibility

- **Status:** Ready for Independent Review
- **Date:** 2026-12-08
- **Phase:** P1a-4 (Runtime-Validated TypeScript SDK & Adversarial Wire Compatibility)
- **Baseline Commit (`main`):** `b57e5c6c620047c387e8422ff5cd9b404e69a3fe` (shares identical code tree with ADR-035 verified implementation `a644ab744c778ed8ecbf57375b0e600370535068`)
- **Implementation Commit:** `bc8019adaab4c3116597762284272c343a037356` (Tree: `91041aeef2338663398e64deef3871ea6feb7f14`)
- **Verification Environment:** `go version go1.27.4 darwin/arm64`, `node v26.12.0`, `npm 11.20.0`, `Google Chrome 158.0.8127.108`, Apple M1 (8 CPUs)
- **Pinned External Toolchain:** `@hey-api/openapi-ts@0.99.0` (MIT) + `typescript@6.0.3` (Apache-2.0) + `valibot@1.6.0` (MIT), lockfile SHA-256 computed in `evidence-manifest.json`
- **Repository:** `https://github.com/ShumaKitayama/goort`

---

## 1. Context & Architecture

P1a-3 established deterministic TypeScript type & Fetch client generation, but `JSON.parse(text) as TData` left an unverified runtime boundary. P1a-4 closes this gap so that:
- Invalid requests fail pre-`fetch()` with `kind: 'validation_error'` (zero HTTP calls).
- Success payloads (`GoortSuccess<TData>`) are returned **only after** bounded streaming UTF-8 decode and runtime schema validation pass.
- Known Problem Details (`GoortKnownProblem<TKnownProblem>`) are validated against their declared OpenAPI schema (supporting both `type.const` and `type.enum`, plus optional `detail`/`field`/`rule` types).
- Unknown extra output fields are preserved (`v.looseObject`) without relaxing known-field validation, while unknown extra input fields are rejected (`v.strictObject`).

Root `go.mod` retains **zero external dependencies** (`github.com/ShumaKitayama/goort`), and `go build` requires no Node.js.

## 2. P1a-4a Validator Spike & Adoption Rationale

Probed `@hey-api/openapi-ts@0.99.0` with `valibot@1.6.0` vs `zod@4.6.7` against a canonical GOort OpenAPI 3.1.1 document (`docs/evidence/p1a4/validator-probe.md`, `validator-probe.log`):
- **Adopted `valibot@1.6.0` (MIT):**
  - `@hey-api/openapi-ts`'s `valibot` plugin natively emits `v.strictObject` for `additionalProperties: false` inputs (whereas its `zod` plugin emitted `z.object`, which silently strips unknown keys).
  - Compiles with **0 errors** under `tsc --noEmit --strict --exactOptionalPropertyTypes`.
  - Zero `eval`/`new Function` (passes strict CSP `script-src 'self'`).
  - Smaller footprint (`1,893,212` bytes on disk; `valibot/dist/index.min.mjs`: `61,326` bytes raw / `14,009` bytes gzip) and tree-shakeable.
- **GOort Thin Refinement Layer (`goort-validators.gen.ts`):**
  - Derived deterministically from the same canonical OpenAPI 3.1.1 JSON alongside `types.gen.ts` and `valibot.gen.ts`.
  - Emits `v.looseObject` for output schemas, `v.strictObject` for input sections, exact `goortOneOf` / `goortAllOf` composition (including same-level sibling keywords alongside `allOf`/`oneOf`/`anyOf`), significant-digit-bounded `BigInt` range checks for `x-goort-int64-range` (`int64_string`/`int64_text`, accepting arbitrary leading zeros and rejecting `+` to match Go `isStrictInt64String`), finite `float64` / signed 32-bit `int32` checks, Unicode rune length (`Array.from(s).length`), and Go-parity `uuid`/`email`/`date-time` checks.

## 3. Wire Semantics, Bounded Decode & Anti-Bypass

- **Anti-Bypass (`GoortClient`):** `executeValidated` requires a `WeakSet`-registered `OperationRuntimeSpec` created only by `sdk.gen.ts`. `GoortClient.rawRequest` returns `Promise<GoortResult<unknown, unknown>>` and is explicitly outside schema validation guarantees.
- **Bounded Streaming Read (`DEFAULT_MAX_RESPONSE_BYTES = 8 MiB`):** `readBoundedBody` reads via `response.body.getReader()`, enforces `min(clientCap, staticMaxResponseBytes)`, cancels the reader on cap breach (`decode_error`, `RESPONSE_TOO_LARGE`) or `AbortSignal` (`aborted`), and decodes UTF-8 with `new TextDecoder('utf-8', { fatal: true, ignoreBOM: true })` (`INVALID_UTF8` on invalid bytes; BOM preserved so `JSON.parse` rejects BOM consistently with Go `encoding/json/v2`).
- **Known Limitations (Explicitly Recorded):**
  - **Duplicate JSON keys on response (`decoderPolicy.duplicateJsonMembers: UNCHECKED_NATIVE_JSON_PARSE`):** Native `JSON.parse` overwrites duplicate keys; request bodies use canonical `JSON.stringify` without duplicates.
  - **Email format parity (`APPROXIMATE`):** `isGoEmail` matches `internal/binding/validation.go:validateEmailString` ASCII/structure rules; rare quoted RFC 5322 display forms may differ.
  - **Nesting depth budget (`MAX_JSON_DEPTH = 64`):** Exceeding 64 levels fails closed to `validation_error` / `decode_error`.

## 4. Verification, Browser E2E & Benchmarks

All checks ran on clean `implementationCommit` (`bc8019adaab4c3116597762284272c343a037356`):
- `./scripts/verify_p1a4.sh` -> **PASS (exit 0)**: `gofmt`, zero root deps, 3-module `build`/`vet`/`test`/`-race`, all 10 fuzz targets (3s each), P1a-0/1/2/3/4 fail-closed selected tests (**45/45** P1a-4 IDs PASS), and `E07` negative self-tests.
- **Real Headless Browser (`D06`, `Google Chrome 158.0.8127.108`):** Verified ESM SDK under strict CSP (`default-src 'self'; script-src 'self'; connect-src 'self'`) for valid Fetch, pre-fetch `validation_error`, invalid response `decode_error`, and `AbortSignal`.
- **Benchmarks (`benchmark-before.log` vs `benchmark-after.log`, Apple M1, Go 1.27.4, 3 runs):**
  - `BenchmarkHealth-8`: `3787–4248 ns/op` (baseline `2507–2556 ns/op`; target `<= 5 µs/op` met in all 3 runs)
  - `BenchmarkCreateOrder-8`: `9359–10044 ns/op` (baseline `6182–7246 ns/op`; 2 of 3 runs `<= 10 µs/op`, 1 run `10.044 µs/op` under host variance)
  - `BenchmarkProjector_Small-8`: `726.7–772.3 µs/op`
  - `BenchmarkOpenAPICompat_Small-8`: `597.4–628.6 ms/op`
  - `BenchmarkSDKGen_Small-8`: `1.273–1.282 s/op`, `Medium-8`: `1.297–1.461 s/op`, `Large-8`: `1.354–1.371 s/op` (RFC `<= 1s` p95 target remains unmet due to Fresh AGC + Node startup).
  - **F02 Per-Stage Breakdown (`gen` / `check` & Node/Codegen split):** Small `gen` `1389.73 ms` (`freshAgcMs=257.59`, `projectionMs=0.43`, `generateMs=585.70`, `publishMs=1.41`), `check` `1255.06 ms`; Large `gen` `1410.75 ms`, `check` `1371.16 ms`. Node startup+probe `301.57 ms`, `@hey-api/openapi-ts` codegen `65.03 ms`, `goort-validators.gen.ts` + I/O delta `12.95 ms`.
  - **F03 Runtime Overhead, Real-HTTP & Init/Memory:** `JSON.parse` baseline `mean=0.398ms` vs `JSON.parse + Valibot` `mean=1.355ms` (30×1000 ops); real-HTTP `rawRequest` `mean=0.251ms` vs validated `healthGet` `mean=0.243ms` / `ordersCreate` `mean=0.312ms`; ESM import/init `8.47 ms`, `deltaHeap=968,152` bytes; `valibot/dist/index.min.mjs` `85,542` bytes raw / `14,825` bytes gzip.

## 5. Open Tracks & Scope Boundaries

- `R05` (`go install` distribution), live GitHub `Trust Tier 1`, business authorization, full PII governance, and formal verification remain separate tracks and are not claimed by P1a-4.
