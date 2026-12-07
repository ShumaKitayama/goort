# oasdiff v1.42.0 Coverage & Limitations (`P1a-2`)

- **Pinned Version:** `oasdiff v1.42.0` (`Apache-2.0`)
- **Observed Probe Log:** `docs/evidence/p1a2/oasdiff-version-and-probe.log`

## 1. Observed Behavior of Pinned Binary
- `oasdiff validate --allow-external-refs=false --format json <spec>`:
  - Exit `0`: valid OAS 3.1.1 document (including `type: ["string","null"]`, `oneOf`, `additionalProperties: false`, `writeOnly: true`, `x-goort-*` extensions).
  - Exit `102`: invalid JSON/YAML or missing file.
  - Exit `123`: disallowed external `$ref` (`encountered disallowed external reference`).
- `oasdiff breaking --allow-external-refs=false --fail-on ERR --format json <base> <rev>`:
  - Exit `0`: JSON `[]` or non-ERR findings.
  - Exit `1`: JSON array with at least one `level: 3` (`ERR`) finding (e.g. `new-required-request-property`, `api-path-removed-without-deprecation` when comparing in reverse for added operations).
  - Exit `102` / `123`: load error / external `$ref` error (treated as `INVALID`).

## 2. Coverage Boundaries (Why Contract Ratchet Remains Authoritative)
| Feature / Change | `oasdiff v1.42.0` | GOort Contract Ratchet (`contracts` + `policy`) |
|---|---|---|
| Path/method add/remove, required request property add | Detected (`ERR`) | Detected (`BLOCK` / `REVIEW`) |
| Optional request property add (`NewClient -> OldServer` strict `additionalProperties: false`) | Not flagged as `ERR` on `candidate -> base` in all cases | Detected (`NewClientToOldServer = BREAKING`) |
| `x-goort-int64-range` 64-bit bounds (`9007199254740993`) | Extension ignored | Evaluated as exact `int64` |
| `x-goort-auth-assumption`, `protected -> public`, `permission` / `tenant` | Extension ignored / security scheme only | `BLOCK` on security downgrade |
| `x-goort-privacy` (`Sensitive` / `non_sensitive` / `unknown`) | Extension ignored | Enforced (`Privacy` axis) |
| `x-goort-reliability` (SRE limits, dynamic `UNKNOWN`), `x-goort-implicit-head` | Extension ignored | Enforced (`Reliability` axis) |
| Query/header duplicate rejection, `omitzero` vs `nullable` | Not evaluated | Evaluated per R01/R02 |
