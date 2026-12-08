# GOort Snapshot v1 -> v2 Migration Guide (A03)

`goort.snapshot/v1` snapshots used `"privacy": "none"` for plain Go fields. Because `goort.snapshot/v2` separates `"non_sensitive"` from `"unknown"`, v1 snapshots are **never** silently reinterpreted as `"non_sensitive"` and **never** silently deleted or overwritten.

## Explicit migration command
```sh
goort snapshot --migrate-v1-to-v2 --from=/trusted/v1/contracts --to=/trusted/v2/contracts [--format=json|text]
```

## Migration guarantees
1. Validates every v1 file's syntax, semantics, version (`goort.snapshot/v1`), and v1 `ContractDigest` before writing anything.
2. Refuses mixed v1/v2 directories, unknown versions, or non-empty target directories.
3. Maps legacy leaf `"none"` / `""` to `"unknown"` (never `"non_sensitive"`).
4. Stages and verifies v2 snapshots via `LoadSnapshotDir`, recording `v1AggregateDigest`, `v2AggregateDigest`, and `approvalRequired: true`.
5. Leaves the original v1 baseline untouched; human approval is required to adopt the migrated v2 baseline under `goort.ratchet.eval/v2`.
