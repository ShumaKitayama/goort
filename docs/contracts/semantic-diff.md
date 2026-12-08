# GOort Semantic Diff (`goort.diff/v1`)

`goort diff --base=<dir> --candidate=<dir>` compares two validated `SnapshotSet`s without mutating source files, snapshots, Git history, or AGC caches.

## Guarantees

- Validity vs compatibility vs policy:
  - `validity`: `VALID | INVALID` (corrupt JSON, duplicate keys, unknown fields, digest mismatch, symlinks, or missing `_app.json` fail with `INVALID`, Exit 1).
  - `compatibility`: directional (`oldClientToNewServer`, `newClientToOldServer`).
  - `policyEvaluation`: always `"NOT_RUN"` in P0d-1 (policy governance is implemented in P0d-2).
- Unclassified change guard: Whenever `old.ContractDigest != new.ContractDigest` and no typed event explains the difference, `UNCLASSIFIED_CONTRACT_CHANGE` (`UNKNOWN`) is emitted.
- Rename and namespace move detection: `SUSPECTED_RENAME` and `SUSPECTED_NAMESPACE_MOVE` are emitted alongside (never replacing) `OPERATION_REMOVED` and `OPERATION_ADDED`.
- Change set digest: Direction-sensitive length-prefixed SHA-256 (`goort.changeset/v1`) over baseline/candidate digests, directional verdicts, sorted `ChangeEvent`s, and `RenameCandidate`s.
