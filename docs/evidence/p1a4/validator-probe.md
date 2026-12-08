# P1a-4a Validator Spike Report (`valibot@1.6.0` vs `zod@4.6.7`)

- **Date:** 2026-12-08
- **Toolchain:** `@hey-api/openapi-ts@0.99.0`, `typescript@6.0.3`, `node v26.12.0`
- **Raw Log:** `docs/evidence/p1a4/validator-probe.log`
- **Decision:** **Adopt `valibot@1.6.0` (MIT)** with `@hey-api/openapi-ts@0.99.0` (`valibot` plugin) + thin GOort extension refinement (`goort-validators.gen.ts`).

## 1. Probe Matrix (§5.2)

| Probe | `valibot@1.6.0` (`valibot` plugin) | `zod@4.6.7` (`zod` plugin) | Notes |
|---|---|---|---|
| Input `additionalProperties: false` | **PASS** (`v.strictObject`) | **FAIL** (`z.object` strips unknown keys) | Valibot plugin natively preserves strict input rejection |
| Output unknown extra fields | `v.object` strips by default -> handled by `v.looseObject` in `goort-validators.gen.ts` | `z.object` strips by default | GOort output validator emitter uses `v.looseObject` |
| `tsc --strict --exactOptionalPropertyTypes` | **PASS** (0 errors) | **PASS** (0 errors) | Both compile cleanly |
| No coercion / no default-filling | **PASS** | **PASS** | Numeric strings rejected for `number`, `NaN` rejected with `v.finite()` |
| `x-goort-int64-range` (`BigInt` range) | Not emitted by generic plugin -> handled by `v.check` in `goort-validators.gen.ts` | Same | Bounded <= 64-char ASCII check + `BigInt` `[min, max]` |
| `go_time_rfc3339` (`v.isoTimestamp()`) | Accepts `Z`, `+09:00`, `-05:30`, fractional nanoseconds | `z.iso.datetime()` | Verified against Go `time.RFC3339` oracle |
| Unicode rune length (`minLength`/`maxLength`) | `v.minLength` uses UTF-16 code units -> handled by `Array.from(s).length` `v.check` | Same | Matches Go `utf8.RuneCountInString` |
| Package size / license / CSP | `1,893,212` bytes / `MIT` / zero `eval`/`new Function` | `6,148,944` bytes / `MIT` | Valibot is 3.2x smaller on disk and tree-shakeable |
| 10,000-op parse micro-benchmark | `2.38 ms` | `2.39 ms` | Comparable runtime speed |

## 2. Architecture Choice

1. Run `@hey-api/openapi-ts@0.99.0` with `['@hey-api/typescript', 'valibot']` on the canonical OpenAPI 3.1.1 JSON to produce `types.gen.ts` and `valibot.gen.ts`.
2. Emit `goort-validators.gen.ts` from the same canonical OpenAPI 3.1.1 JSON using `valibot` primitives (`v.strictObject`, `v.looseObject`, `v.union`, `v.literal`, `v.pipe`, `v.check`, `v.safeParse`) so every operation section (`path`, `query`, `headers`, `body`), `2xx` response, and declared Problem variant is bound and enforces all GOort extensions (`x-goort-int64-range`, finite `float64`, signed 32-bit `int32`, Unicode rune lengths, `goort_uuid_parse`, `goort_mail_parse_address`, `go_time_rfc3339`) with zero custom recursive JSON Schema engine.
