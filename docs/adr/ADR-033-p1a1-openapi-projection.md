# ADR-033: P1a-1 Deterministic OpenAPI 3.1.1 Projection

- **Status:** Ready for Independent Review
- **Date:** 2026-12-06
- **Phase:** P1a-1 (Deterministic OpenAPI 3.1 Projection)
- **Baseline Commit:** `6983ce5f9b535ebd07abbfd8b46d293652bb0c54` (Tree: `60bbf0b2f2a3a1537995da31b3006794b7353a71`)
- **Prior PR #6 Merge Base:** `1e4ede8b4f398c3f57ad7357af2f1613fd20bf3e`
- **Implementation Commit (Rev 4):** `a4ecd5113b97959263a4a3a97905e7b8ec6511d2` (Tree: `20cb33559ac33fddfba51869c605b3674909a07c`)
- **Verification Environment:** `go version go1.27.4 darwin/arm64`, Apple M1 (8 CPUs), `Darwin 27.2.0 arm64`
- **Repository:** `https://github.com/ShumaKitayama/goort`

---

## 1. Context & Scope

P1a-1 adds deterministic, fail-closed **OpenAPI 3.1.1** specification projection derived strictly from **Fresh AGC** (`NoCache: true`) `agc.AnalysisResult` (`GraphVersion: "0.1"`, `SchemaIRVersion: "goort.schema/v2"`).

### In Scope
- `tools/internal/openapi/`: OpenAPI 3.1.1 projector (`Project`), canonical JSON serialization (`encoding/json/v2` with `Deterministic(true)`), `ProblemDetails` RFC 9457 error projection, and structural self-validation (`ValidateDocument`).
- `tools/internal/cli/gen.go` & `tools/internal/cli/cli.go`: `goort gen openapi` CLI subcommand (`--out`, `--out=-`, `--check`, `--entrypoint`, `--title`, `--api-version`, `--auth-scheme`, `--auth-cookie-name`, `--format=text|json`).
- Offline external OpenAPI 3.1.1 validation in `tools/internal/openapi/p1a1_acceptance_test.go` using pinned `github.com/santhosh-tekuri/jsonschema/v6 v6.0.3` against official OAS 3.1.1 schema (`https://spec.openapis.org/oas/3.1/schema/2025-02-13`, local `#/` refs only, stored at `tools/internal/openapi/testdata/oas311-schema.json`).
- `scripts/verify_p1a1.sh` using fail-closed `scripts/verify_selected_tests.py`.

### Out of Scope (Unchanged / Deferred)
- TypeScript SDK generation (`P1a-3+`), `oasdiff` / OpenAPI compatibility gate (`P1a-2`), `R05`, and live GitHub Trust Tier 1 settings remain **out of scope / open**.
- Core runtime (`internal/binding`, `internal/runtime`, `internal/schema`, `internal/privacy`) was **not modified**; root `go.mod` retains **zero external dependencies** (`github.com/ShumaKitayama/goort`).

---

## 2. Architecture & Design Decisions

### 2.1 Fresh Graph Only & App Isolation
- `goort gen openapi` unconditionally sets `NoCache: true` on `agc.NewService().Check`, never reading or writing `.goort/cache`.
- Multi-entrypoint applications fail closed unless `--entrypoint` is specified. Only the selected `ContractEntrypoint` and its `ContractOperation`s are projected; unrelated entrypoints do not alter the projected document or `x-goort-entrypoint-digest`.
- Any `LoadErr`, AGC `ERROR` diagnostic, unknown `GraphVersion`/`SchemaIRVersion`, or unsupported `WireFormat` aborts projection with non-zero exit status and zero partial output.

### 2.2 Path, Method, Collision, and Implicit `HEAD` Rules
- Supports `GET`, `POST`, `PUT`, `PATCH`, `DELETE`. `GET` with non-nil `InputSchema.Body` is rejected.
- Path template parameters (`{id}`) are extracted, verified against `InputSchema.Path`, and marked `in: "path"`, `required: true`.
- Duplicate `operationId`s, duplicate `(method, path)`, and isomorphic path collisions (e.g., `/users/{id}` vs `/users/{userId}` on the same method) are rejected.
- `GET` operations emit `x-goort-implicit-head: true` without inflating `operationCount`, matching `net/http` `ServeMux` behavior (verified on loopback HTTP with empty response body).

### 2.3 Schema IR to JSON Schema 2020-12 / OAS 3.1.1 Mapping & Fidelity Boundaries

| GOort Schema IR | OpenAPI 3.1.1 / JSON Schema 2020-12 | Extension / Fidelity Boundary |
|---|---|---|
| `string` | `{"type":"string"}` (+ `minLength`/`maxLength`/`format:"email"\|"uuid"`) | Go `utf8.RuneCountInString` vs JSON Schema UTF-16/Unicode codepoint caveats noted in `x-goort-schema-fidelity` |
| `sensitive_string` | `{"type":"string","writeOnly":true}` | Forbidden in output (`output.<field>: Sensitive is forbidden`); sentinel never leaked |
| `bool` | `{"type":"boolean"}` | Exact |
| `int32` | `{"type":"integer","format":"int32","minimum":...,"maximum":...}` | Clamped to `[-2147483648, 2147483647]`; empty range rejected |
| `int64_string` | `{"type":"string","pattern":"^-?[0-9]+$"}` | `x-goort-wire-format`, `x-goort-int64-range` (stringified 64-bit bounds; avoids JS/JSON float64 loss at `9007199254740993`) |
| `int64_text` | `{"type":"string","pattern":"^[+-]?[0-9]+$"}` | `x-goort-wire-format`, `x-goort-int64-range` (query/path/header `strconv.ParseInt`) |
| `float64` | `{"type":"number","format":"double"}` | Finite-only runtime guarantee noted via `x-goort-schema-fidelity` |
| `rfc3339` | `{"type":"string","format":"date-time"}` | Exact |
| `array` | `{"type":"array","items":...}` | Nullable array uses `type: ["array","null"]` |
| `object` | `{"type":"object","properties":...}` | Input objects enforce `additionalProperties: false`; output objects omit `additionalProperties: false` to allow forward-compatible additions |
| `Body == nil` vs `Body == []FieldSchema{}` | `requestBody` omitted vs `requestBody.required: true` with `{}` object | Preserved end-to-end across `internal/schema`, `encoding/json/v2` `omitzero`, and `tools/internal/openapi` |
| Reserved Headers | Rejected (`Accept`, `Content-Type`, `Authorization`, case-insensitive) | Prevents unrepresentable/ambiguous header declarations |

### 2.4 Error Responses (`application/problem+json`) & Status Semantics
- Only `2xx` success statuses (`200..299`, excluding `205` and `204` with non-empty output) are accepted, matching `app.go:159`; any collision between `SuccessStatus` and an error status is rejected fail-closed.
- `204 No Content` emits no `content` block; `200` with `Body struct{}` emits `{}` schema; `204` with non-empty body and unsupported/non-2xx statuses (e.g. `205`, `302`, `400`, `500`) are rejected.
- `tools/internal/agc/extractor.go` matches runtime `route.go` default `Status` semantics (`PublicPost`/`AuthPost` default to `200`, `TenantPost` defaults to `201`).
- Declared `ErrorSpec` validation is **shared** via `internal/schema/errorspec.go` (`ValidateErrorSpecs`, `IsReservedErrorCode`, including `CodeCSRFRejected`) between runtime `error.go` (`validateErrorSpecs`) and `tools/internal/openapi/errors.go`: empty `Code`, reserved framework error codes (all 14 codes), duplicate `Code` (even when identical), and statuses outside `400..599` (or `500`) are rejected identically by both `goort.New` and `openapi.Project`.
- Standard-less 4xx/5xx error statuses (e.g. `499`) fall back cleanly to the single variant's `Title` (or `"HTTP <status> Error"`) for `Response.Description`.
- Multiple declared domain errors sharing the same HTTP status (e.g. `409` `DUPLICATE` + `CONFLICT`) are preserved as `oneOf` branches without overwriting.
- Framework errors (`400`, `401`, `403`, `413`, `415`, `500`, `503`, `504`) match exact runtime `ProblemDetails` `type` URIs: binding errors (`INVALID_JSON`, `INVALID_TYPE`, `VALIDATION_FAILED`, `AMBIGUOUS_INPUT`, `PAYLOAD_TOO_LARGE`, `UNSUPPORTED_MEDIA_TYPE`) use `https://goort.dev/problems/<CODE>` (with `tenant` routes also permitting lowercase `validation-failed` per `pipeline.go:261`), while pipeline errors use lowercase slugs (`.../unauthenticated`, `.../forbidden`, `.../csrf-rejected`, `.../internal-error`, `.../overloaded`, `.../timeout`). Undeclared errors and panics are masked as `500` without leaking internal strings or PII.

### 2.5 Security, `AuthAssumption`, and Dynamic Contracts
- Entrypoints with protected operations (`authenticated` / `tenant`) **require** explicit `--auth-scheme=bearer` or `--auth-scheme=cookie` (no silent inference).
- Emits `x-goort-auth-assumption` with `"status": "DECLARED_UNVERIFIED"` because static analysis does not prove runtime token/session verification.
- Dynamic `CSRFContract.TrustedOriginsState == "UNKNOWN"` and dynamic SRE limits are preserved as-is without false static guarantees; 64-bit reliability limits are stringified in `x-goort-reliability`.

### 2.6 CLI Contract & Atomic Write
- `goort gen openapi --out=-` writes pure OpenAPI 3.1.1 JSON to `stdout` only (even when `--format=json`).
- `--check` is strictly read-only, rejects `--out=-` (exit `2`), and exits `1` on drift or missing target without modifying disk.
- File writes reject symlinks and directories, create a same-directory temp file, `Sync` + `Close` + `Chmod(0o644)` + `os.Rename`, preserving any existing file on error or cancellation.

---

## 3. Verification & Performance Summary

All checks were executed on clean `implementationCommit` (`a4ecd5113b97959263a4a3a97905e7b8ec6511d2`):
- `./scripts/verify_p1a1.sh` -> **PASS (exit 0)**:
  - `gofmt -l .`: clean
  - Root `GOWORK=off go list -m all`: `github.com/ShumaKitayama/goort` (zero external deps)
  - 3-module `go build`, `go vet`, `go test -count=1`, `go test -race -count=1` (`-mod=readonly`): all PASS
  - All 10 existing fuzz targets (3s each): all PASS
  - Fail-closed `verify_selected_tests.py`: verified P1a-0 regressions + all 9 `tools/internal/openapi` `TestP1a1_*` suites + both `tools/internal/cli` `TestP1a1_*` suites + H07 negative self-tests.
- **External OAS 3.1.1 Validator (`santhosh-tekuri/jsonschema/v6 v6.0.3`)**: PASS on positive projected docs; negative tests confirmed mutated invalid OAS (`openapi: "2.0.0"`) and invalid request payloads are rejected.
- **Real Wire Parity (`TestP1a1_H01_RealWireParityLoopback`)**: External fixture module compiled and served over real loopback TCP (`127.0.0.1:0`), verifying HTTP status AND validating EVERY actual HTTP response body against the projected OpenAPI JSON Schema via `santhosh-tekuri/jsonschema/v6`: `200 {}`, implicit `HEAD` empty body, `204`, `201` with `int64` `9007199254740993`, `400` (`INVALID_JSON`, `INVALID_TYPE`, `VALIDATION_FAILED`), `401` (`UNAUTHENTICATED`), `403` (`FORBIDDEN`), `409` (`DUPLICATE` & `CONFLICT`), `413` (`PAYLOAD_TOO_LARGE`), `415` (`UNSUPPORTED_MEDIA_TYPE`), `500` (`INTERNAL_ERROR`, panic masked), `503` (`OVERLOADED` concurrent saturation), and `504` (`REQUEST_TIMEOUT`).
- **Benchmarks (`benchmark-after.log`, Apple M1, Go 1.27.4)**:
  - HTTP hot path unchanged: `BenchmarkHealth-8` `3788–3880 ns/op` (budget ≤5 µs/op), `BenchmarkCreateOrder-8` `9551–9777 ns/op` (budget ≤10 µs/op).
  - Projector (`BenchmarkProjector_*`, 5 runs): Small `723–905 µs/op`, Medium `4.66–4.91 ms/op`, Large `21.14–21.68 ms/op` (linear scaling).
  - AGC Fresh (`BenchmarkAGC_*`, 3 runs): SmallFresh `0.85–1.05 s/op`, MediumFresh `1.04–1.07 s/op`.
  - CLI `goort gen openapi` (`mediumapp` `public-api`, 5 runs, `190,751` bytes): `p50 = 216.55 ms`, `p95 = 638.32 ms`.

---

## 4. Handoff to P1a-2 & Open Items
- **P1a-2 (`oasdiff` / OpenAPI compatibility gate)**: Consumes deterministic OpenAPI 3.1.1 output from `goort gen openapi --out=... --format=json` and `x-goort-projection-version` / `x-goort-entrypoint-digest` / `x-goort-int64-range` / `x-goort-auth-assumption`.
- **Open items (unchanged)**: `R05` and live GitHub `Trust Tier 1` repository settings remain outside P1a-1 scope.
