# GOort Privacy Classification Specification (v0.1-P0e-1)

## 1. Three-State Privacy Semantics
1. `sensitive`: Declared via `goort.Sensitive[T]`. Forbidden in Output DTOs and non-Body inputs (`INVALID`).
2. `non_sensitive`: Explicitly declared via `goort:"non_sensitive"` on leaf fields (or structural `object`/`array` containers whose leaves carry their own classification).
3. `unknown`: Default for all plain Go leaf fields lacking `goort:"non_sensitive"`. Never implicitly treated as `non_sensitive`.

## 2. Ratchet Policy Rules
- `GOORT-RATCHET-PRIV-001` (`BLOCK`, SafetyFloor): Downgrading `sensitive` to `non_sensitive`, `unknown`, or legacy `none`.
- `GOORT-RATCHET-PRIV-002` (`INFO`): Upgrading a field to `sensitive`.
- `GOORT-RATCHET-PRIV-003` (`REVIEW`, SafetyFloor): Adding any new field (including inside a new Operation, new App, nested struct, or slice element) with `unknown`/`none` classification, or removing `non_sensitive`.
- `GOORT-RATCHET-PRIV-004` (`REVIEW`, SafetyFloor): Adding any new leaf field declared `non_sensitive` (A01), or changing an existing `unknown`/`none` field to explicit `non_sensitive` (requires human confirmation).

## 3. v1 -> v2 Migration
`SchemaIRVersion` is bumped to `goort.schema/v2` and `SnapshotSchemaVersion` to `goort.snapshot/v2`. Legacy `goort.snapshot/v1` `"none"` values are recognized via `IsUnclassified()` and NEVER implicitly upgraded to `non_sensitive`.
