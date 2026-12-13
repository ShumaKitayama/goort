# P1b-2b limitations

- `goort gen agents --check` validates local relative Markdown links and fenced `goort` CLI commands; it does not fetch external `http://` or `https://` URLs or execute arbitrary shell scripts.
- Concrete paths, entrypoints, operation IDs, and rule IDs in fenced `goort` commands are verified against disk and Fresh AGC; angle-bracket placeholders such as `<ruleId>` are skipped.
- `goort check` and `goort verify --fast` report static and provisional checks only (`runtimeRegistryParity: NOT_RUN`, `businessAuthorization: UNKNOWN`).
- All local verification runs execute at Trust Tier 0 and cannot grant merge or release approval.
- Browser proxy and full-stack E2E flows remain covered by P1b-2a (`scripts/verify_p1b2a.sh`) rather than `verify_p1b2b.sh`.
