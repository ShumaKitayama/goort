# GOort HTTP Wire Contract Specification (v0.1-P0e-1)

## 1. Supported Methods & Responses
- **Methods:** `GET`, `POST`, `PUT`, `PATCH`, `DELETE`.
- **Implicit `HEAD` on `GET`:** `net/http.ServeMux` automatically serves `HEAD` for `GET` routes with identical status and headers and an empty response body.
- **`204 No Content`:** Requires `goort.NoContent` output type; emits zero body bytes.
- **`Content-Type`:** Success JSON responses use `application/json`; error responses use RFC 9457 `application/problem+json`.

## 2. Wire Type Encoding Rules
- `int64`: Serialized as JSON string (`json:",string"`) to preserve >53-bit integer precision in JS/TS clients (`int64_string`).
- `int32`: Serialized as JSON number (`int32`).
- `float64`: Must be finite; `NaN` and `±Inf` are rejected.
- `time.Time`: RFC 3339 (`rfc3339`).
- `required` / `optional` / `nullable` / `omitzero`: `*T` without `omitzero` encodes `null` when `nil`; `omitzero` omits zero values.
- `[]T`: Non-omitted `nil` slices and empty `[]T{}` both serialize as JSON `[]` (`FormatNilSliceAsEmpty(true)` in `internal/binding`), never `null`. When `omitzero` is specified, a `nil` slice is omitted from the JSON object.

## 3. OpenAPI `HEAD` Representation Options for P1a
*(Analysis only; OpenAPI generator is deferred to P1a)*
- **Option A (Implicit HTTP capability):** Do not emit a separate `head` operation in OpenAPI; document that `GET` endpoints support `HEAD` via `net/http.ServeMux` without body. Keeps OpenAPI operation counts 1:1 with `OperationID` and avoids duplicate TS SDK methods.
- **Option B (Explicit `head` path item):** Emit a `head` operation on every `GET` path referencing `GET`'s parameters/responses without body. Increases generated SDK surface and diverges from `RegistrySnapshot.Operations`.
- **Recommendation for P1a:** Option A (with optional `x-goort-implicit-head: true` extension if needed), preserving 1:1 parity between `OperationID`, `RegistrySnapshot`, and OpenAPI `operationId`.
