# ADR-039: Agent Interface, Thin AGENTS.md, and Structured Repair Workflow

- **Status:** Ready for Independent Review (Owner acceptance pending)
- **Issue:** [#23](https://github.com/ShumaKitayama/goort/issues/23)
- **Specification:** [P1b-2b specification](../rfc/v0.1-p1b2b-agent-repair-workflow-spec.md)
- **Baseline Commit:** `726e69f8857ef2ab2c8e584fefdfcae12c5e7b94` (tree `932b6689047a9e11f64f2017dc79d747d235a428`)
- **Implementation Commit:** `585c6af2a1648a25937b3d423ef84815e2b256f2` (tree `eb60dce9d54fb2bc4de46a1ef8e40356bb5504f0`)

## Context

Coding agents working on GOort applications need a concise, accurate navigation entry point (`AGENTS.md`) and a deterministic CLI repair loop (`check` / `verify --fast` -> `impact` -> `explain` -> edit Go -> regenerate -> `verify --full` / `gen agents --check`). Duplicating schemas or runbooks inside `AGENTS.md` creates drift and bloats context; conversely, stale links, renamed operations, or invalid CLI flags silently mislead agents.

## Decision

1. **Thin `AGENTS.md` Generator and Checker (`tools/internal/agentdoc`, `goort gen agents`):**
   - `goort gen agents` uses Fresh AGC (`NoCache: true`) to render a deterministic `AGENTS.md` strictly capped at `<= 100` lines (default `DefaultMaxLines = 100`, 39 lines for `examples/fullstack/AGENTS.md`) linking to canonical contract snapshots, OpenAPI specs, generated TypeScript SDKs, README, and [AI repair workflow](../cli/ai-workflow.md).
   - `goort gen agents --check` performs read-only validation of line count, local Markdown references, fenced `goort` subcommands and flags, concrete path/entrypoint/operation/rule targets against Fresh AGC, and forbids self-approval/trust-escalation flags.
   - Generated commands carry the build tags and package patterns needed to reproduce the guide. The guide’s Fast check still evaluates the whole module with the same build tags.
   - The generator pairs each example operation with its declaring entrypoint. The checker reports a mismatched pair with `GOORT-AGENT-004`.
2. **Canonical Agent Doc Rules (`tools/internal/agc/catalog.go`):**
   - Added `GOORT-AGENT-001` through `GOORT-AGENT-005` so `goort explain <ruleId> --format=json` and `goort explain --all` describe line-budget, stale-link, CLI-syntax, stale-target, and self-approval-flag violations with actionable `sourceLocation` (`file`, `line`, `column`) and `nextAction: FIX`.
3. **Structured Repair Loop and Approval Boundary (`docs/cli/ai-workflow.md`, `docs/cli/reference.md`):**
   - Documented the full repair workflow, `nextAction` semantics (`FIX`, `ESCALATE_TO_HUMAN`, `RETRY_ENVIRONMENT`, `NONE`), explicit verification limitations (`runtimeRegistryParity: NOT_RUN`, `businessAuthorization: UNKNOWN` in static/Fast modes), and the Trust Tier 0 boundary where merge/release approval remains with the independent reviewer and project owner.

## Consequences

- `examples/fullstack/AGENTS.md` stays synchronized with Fresh AGC and fails CI/verification (`GOORT-AGENT-001`..`005`, exit `1`) whenever references, operations, or example commands drift.
- Independent agents can diagnose, explain, repair, and re-verify seeded contract violations using only `AGENTS.md`, `docs/cli/ai-workflow.md`, and the `goort` CLI (`AGENT-05`).
- Root Go module maintains zero external dependencies (`github.com/ShumaKitayama/goort`).
- See [review-handoff.md](../evidence/p1b2b/review-handoff.md), [test-matrix.json](../evidence/p1b2b/test-matrix.json), and [limitations.md](../evidence/p1b2b/limitations.md) for verification evidence and scope.
