# GOort Ratchet Rule Catalog (`goort.ratchet.rules/v1`)

All rules are inspectable via `goort explain <ruleId> --format=json` and `goort explain --all`.

| RuleID | Axis | Default | Safety Floor | Summary |
|---|---|---|---:|---|
| `GOORT-RATCHET-SEC-001` | security | `BLOCK` | yes | Authorization boundary weakened (`Tenant->Auth/Public`, `Auth->Public`) |
| `GOORT-RATCHET-SEC-002` | security | `BLOCK` | yes | Existing Permission removed or modified |
| `GOORT-RATCHET-SEC-003` | security | `BLOCK` | yes | CSRF protection weakened or origins/bypass expanded |
| `GOORT-RATCHET-SEC-004` | security | `REVIEW` | no | New public operation or unapproved permission introduced |
| `GOORT-RATCHET-SEC-005` | security | `INFO` | no | Access boundary tightened or explicitly approved permission reused |
| `GOORT-RATCHET-COMP-001` | compatibility | `BLOCK` | yes | Operation/App removal, Method/Path change, or `OldClientToNewServer BREAKING` |
| `GOORT-RATCHET-COMP-002` | compatibility | `BLOCK` | yes | Suspected operation rename or namespace move |
| `GOORT-RATCHET-COMP-003` | compatibility | `REVIEW` | no | `NewClientToOldServer BREAKING`, `POTENTIALLY_BREAKING`, or `UNKNOWN` |
| `GOORT-RATCHET-COMP-004` | compatibility | `INFO` | no | Bidirectionally `COMPATIBLE` change |
| `GOORT-RATCHET-PRIV-001` | privacy | `BLOCK` | yes | `Sensitive[T]` classification removed or downgraded |
| `GOORT-RATCHET-PRIV-002` | privacy | `INFO` | no | `Sensitive[T]` classification strengthened |
| `GOORT-RATCHET-REL-001` | reliability | `BLOCK` | yes | Effective SRE resource limit removed |
| `GOORT-RATCHET-REL-002` | reliability | `REVIEW` | no | SRE profile or resource limit adjusted |
| `GOORT-RATCHET-VALID-001` | validity | `INVALID` | yes | Unclassified contract change or invalid snapshot/policy |
