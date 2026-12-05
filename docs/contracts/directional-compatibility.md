# GOort Directional Compatibility Specification (v0.1-P0e-1)

- `OldClientToNewServer` and `NewClientToOldServer` are always evaluated independently.
- **Output `FIELD_ADDED`:**
  - `OldClientToNewServer`: `POTENTIALLY_BREAKING` (old client may reject unknown fields).
  - `NewClientToOldServer`: `COMPATIBLE` if `omitzero`, `POTENTIALLY_BREAKING` if nullable without `omitzero`, `BREAKING` if required (`OmitNever`, non-nullable).
- **`policy.compatibilityAssumptions.allowUnknownOutputFields`:** Relaxes **ONLY** `OldClientToNewServer` to `COMPATIBLE`. It **NEVER** relaxes `NewClientToOldServer`.
