# AI Agent Workflow Guide

GOort provides a deterministic, read-only CLI feedback loop for any coding agent (Codex, Cursor, Claude Code, Antigravity, or CI scripts) without requiring an IDE plugin or MCP server.

---

## Standard Feedback Loop

```text
Understand (graph) -> Assess Impact (impact) -> Modify -> Check (check) -> Explain (explain) -> Repair -> Recheck (check)
```

1. **Understand a single operation with minimal context:**
   ```sh
   goort graph --entrypoint=public-api --operation=orders.create --format=json
   ```
2. **Assess static impact before editing a shared DTO or package:**
   ```sh
   goort impact --target=type:example.com/app/shared/dto.ContactIn --format=json
   ```
3. **Verify changes statically:**
   ```sh
   goort check --format=json
   ```
   - Inspect `diagnostics[].nextAction`:
     - `FIX`: fixable in code using `remediation` and `goort explain <ruleId> --format=json`.
     - `ESCALATE_TO_HUMAN`: requires human security/architecture review (e.g., `GOORT-PRIV-003`).
     - `RETRY_ENVIRONMENT`: transient environment/in-flight mutation.
4. **Confirm without AGC cache when doing final verification:**
   ```sh
   goort check --no-cache --format=json
   ```
5. **Integrate with standard Go tooling:**
   ```sh
   go vet -vettool=bin/goort-vet ./...
   ```
