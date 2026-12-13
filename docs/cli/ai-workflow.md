# AI agent workflow guide

GOort gives coding agents (Codex, Cursor, Claude Code, Antigravity, or CI scripts) a deterministic, read-only CLI loop. No IDE plugin or MCP server is needed.

## Repair loop

```text
check / verify --fast -> impact -> explain -> edit Go -> regenerate -> verify --full & gen agents --check
```

1. Inspect contracts and diagnostics:
   ```sh
   goort check --format=json
   goort verify --fast --format=json
   ```
   Read `diagnostics[].ruleId`, `diagnostics[].sourceLocation`, `scope`, and `diagnostics[].nextAction` (or `nextActions[]` in `verify`):
   - `FIX`: fixable in code using `remediation` and `goort explain <ruleId> --format=json`.
   - `ESCALATE_TO_HUMAN`: requires human security or architecture approval (for example, `GOORT-PRIV-003` or Ratchet `REVIEW`). Do not work around it.
   - `RETRY_ENVIRONMENT`: transient environment or in-flight file mutation. Re-run once the workspace settles.
   - `NONE`: no action needed.

2. Check blast radius before editing a shared type or operation:
   ```sh
   goort impact --target=operation:<operationId> --format=json
   goort impact --target=type:<pkgPath.TypeName> --format=json
   ```

3. Read rule details and safe patterns:
   ```sh
   goort explain <ruleId> --format=json
   ```

4. Edit Go code, then regenerate downstream contracts if needed:
   ```sh
   goort snapshot --write
   goort gen openapi --out=<openapi.json>
   goort gen sdk --out=<sdk-dir>
   goort gen agents --out=AGENTS.md
   ```

5. Run final read-only checks before handoff:
   ```sh
   goort verify --full --sequential --format=json
   goort gen agents --check --format=json --out=AGENTS.md
   ```

## Limits and approval boundary

- `goort check` and `goort verify --fast` run static and provisional checks only. They report `runtimeRegistryParity: NOT_RUN` and `businessAuthorization: UNKNOWN`.
- `goort verify --full` marks unconfigured stages as `NOT_RUN` or `NOT_APPLICABLE`. Required stages that are `NOT_RUN`, `UNKNOWN`, `FAIL`, `ERROR`, or `BLOCKED` prevent `PASS`.
- Local CLI runs stay at Trust Tier 0. Never pass self-approval flags (`--approved`, `--trusted`, `--trust-tier`, `--skip-required-verification`); the CLI rejects them with exit code `2`. Merge and release approval belongs to the independent reviewer and project owner.
