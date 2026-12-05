# GOort Semantic Diff (`goort.diff/v1`)

`goort diff --base=<dir> --candidate=<dir>` compares two validated `SnapshotSet`s without mutating source files, snapshots, Git history, or AGC caches.

## Key Guarantees

- **Validity vs Compatibility vs Policy:**
  - `validity`: `VALID | INVALID` (corrupt JSON, duplicate keys, unknown fields, digest mismatch, symlinks, or missing `_app.json` fail with `INVALID`, Exit 1).
  - `compatibility`: directional (`oldClientToNewServer`, `newClientToOldServer`).
  - `policyEvaluation`: always `"NOT_RUN"` in P0d-1 (policy governance is implemented in P0d-2).
- **Unclassified Change Guard:** Whenever `old.ContractDigest != new.ContractDigest` and no typed event explains the difference, `UNCLASSIFIED_CONTRACT_CHANGE` (`UNKNOWN`) is emitted.
- **Rename & Namespace Move Detection:** `SUSPECTED_RENAME` and `SUSPECTED_NAMESPACE_MOVE` are emitted alongside—never replacing—`OPERATION_REMOVED` and `OPERATION_ADDED`.
- **Change Set Digest:** Direction-sensitive length-prefixed SHA-256 (`goort.changeset/v1`) over baseline/candidate digests, directional verdicts, sorted `ChangeEvent`s, and `RenameCandidate`s.
