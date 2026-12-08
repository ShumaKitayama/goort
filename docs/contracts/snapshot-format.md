# GOort Contract Snapshot Format (`goort.snapshot/v1`)

## Directory layout

```text
.goort/
└── contracts/
    ├── public-api/
    │   ├── _app.json
    │   ├── orders.create.json
    │   └── orders.list.json
    └── admin-api/
        ├── _app.json
        └── users.get.json
```

- Explicit `AppID` required: Every `goort.New` entrypoint included in snapshots must declare an explicit compile-time constant `Options.AppID` matching `^[a-z][a-z0-9-]{1,62}$`.
- No aggregate index file: No `index.json` or `contracts.lock` is committed, minimizing Git merge conflicts when parallel agents edit independent operations.
- 0-operation Apps: Represented by `<appId>/_app.json`.

## Envelopes and digests

- `_app.json` (`kind: "app"`): Holds `snapshotSchemaVersion`, `kind`, `entrypointId`, `contractDigest`, and `contract` (`globalConcurrency`, `csrfContract`).
- `<operationId>.json` (`kind: "operation"`): Holds `snapshotSchemaVersion`, `kind`, `entrypointId`, `operationId`, `contractDigest`, and `contract`.
- Excluded metadata: Source file paths, line numbers, timestamps, execution timings, cache state, and policy decisions are excluded from snapshot contracts.
- Digests: `sha256:<64 lowercase hex>` over deterministic compact JSON (`encoding/json/v2` + `json.Deterministic(true)`). Aggregate Digest binds `(entrypointId, kind, operationId, contractDigest)` with length-prefixed SHA-256.
