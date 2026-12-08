# P1a-3a Generator Spike Report (`@hey-api/openapi-ts`)

- **Candidate:** `@hey-api/openapi-ts@0.99.0` (MIT) + `typescript@6.0.3` (Apache-2.0)
- **Runtime:** `node v26.12.0` (`engines.node: ">=22.18.0"`), `npm 11.20.0`
- **Lockfile:** `tools/sdkgen/package-lock.json` (`sha256: aac4c625652073ea26217cddae1f1b41422b282d837d8e59f0df6ffdd4db98bc`)
- **Decision:** **Conditional Go (`goort-heyapi-ts-v1`)**

## Observed Behavior & Coverage

1. **TypeScript Compiler Compatibility:**
   - `typescript@7.0.2` failed with `TypeError: Cannot read properties of undefined (reading 'AnyKeyword')` because `@hey-api/openapi-ts@0.99.0` requires the TypeScript 5.x/6.x JS compiler API (`peerDependencies: ">=5.5.3 || >=6.0.0"`). Pinning `typescript@6.0.3` (matching Hey API's own `devDependencies`) resolves this cleanly.
2. **Type Projection (`@hey-api/typescript`):**
   - `int64_string` / `int64_text` -> `string` (precision preserved for `9007199254740993`, `9223372036854775807`, `-9223372036854775808`).
   - `anyOf: [{type: "string"}, {type: "null"}]` -> `string | null` (required) or `string | null | undefined` (optional/`omitzero`).
   - `date-time` -> `string` (no auto `Date` conversion).
   - `204` -> `void`; `200 {}` -> `{ [key: string]: unknown }`.
   - `oneOf` + `allOf` Problem Details -> discriminated union of `ProblemDetails & { code: '...'; status: ...; title: '...'; type: '...' }`.
   - `types.gen.ts` compiles with 0 errors under `tsc --noEmit --strict --exactOptionalPropertyTypes`.
3. **Why `@hey-api/client-fetch` was NOT used directly:**
   - `@hey-api/client-fetch`'s bundled `client/*.gen.ts` and `core/*.gen.ts` emitted 12 `TS2379`/`TS2375` errors under `--exactOptionalPropertyTypes: true`, and did not enforce GOort's `known_problem` vs `unknown_problem` vs `decode_error` vs `transport_error` vs `aborted` classification, `redirect: 'manual'`, `same-origin` credentials, or `OperationRuntimeSpec` auth isolation.
   - Instead, `tools/sdkgen/generate.mjs` uses `@hey-api/typescript` for all OpenAPI schema types and emits a small, deterministic, zero-dependency `goort-runtime.gen.ts` + `sdk.gen.ts` derived from the exact same OpenAPI 3.1.1 JSON, compiling with **0 errors** under `--strict --exactOptionalPropertyTypes`.
   - Full runtime response schema validation (Valibot/Zod) remains out of scope (`NOT_IMPLEMENTED`) and is deferred to P1a-4.
