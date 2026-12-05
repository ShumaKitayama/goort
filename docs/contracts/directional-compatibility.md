# GOort Directional Compatibility Specification (v0.1-P0e-1)

- `OldClientToNewServer` and `NewClientToOldServer` are always evaluated independently.
- **Output `FIELD_ADDED`:**
  - `OldClientToNewServer`: `POTENTIALLY_BREAKING` (old client may reject unknown fields).
  - `NewClientToOldServer`: `COMPATIBLE` if `omitzero`, `BREAKING` for all required (`OmitNever`) fields regardless of `OutputNullable` (A02: nullable values do not permit field omission).
- **`policy.compatibilityAssumptions.allowUnknownOutputFields`:** Relaxes **ONLY** `OldClientToNewServer` to `COMPATIBLE`. It **NEVER** relaxes `NewClientToOldServer`.
