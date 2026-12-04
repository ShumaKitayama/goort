# Architecture and roadmap

## Harness-Native Architecture

[GOort RFC v1.1](rfc/goort-RFC-v1.1.md) describes three parts of the development harness.

| Principle | Role in the design |
| --- | --- |
| Constraint | Typed Go declarations and runtime boundaries encode the rules an operation must follow. |
| Feedback | Planned graph views, contract diffs, and structured diagnostics show the effects of a change. |
| Trust | Independent verification and approval use declared rules and recorded evidence. |

The RFC gives the person or agent making a change a local harness for quick feedback. An independently controlled CI harness is intended to run release checks and hold approval authority. A successful check gives evidence about the cases it exercised.

## P0b runtime

Applications declare typed routes and call `goort.New`. During registration the runtime validates the declarations, builds a normalized schema and binding plans from Go types, and registers handlers with `http.ServeMux`. `App` implements `http.Handler` and provides operation metadata through `Operations()`.

For registered routes, admission and cross-origin checks precede authentication and authorization where required. The runtime binds and validates the request before it calls the handler, then validates and encodes the response under a size limit. The core observation interface can be used with the optional OpenTelemetry adapter. The `tools` module tests parity between runtime schema extraction and a static extraction prototype.

- [ADR-020](adr/ADR-020-http-foundation.md) records the HTTP foundation decision.
- [ADR-021](adr/ADR-021-p0a-schema-and-binder.md) records the schema and binding design.
- [ADR-022](adr/ADR-022-p0b-security-and-reliability.md) records P0b boundaries, acceptance criteria, and benchmark conditions.

## Roadmap

| Stage | Scope |
| --- | --- |
| Phase 0 and P0a | HTTP feasibility work, followed by the typed runtime, unified schema and binder, and schema parity tests. |
| P0b | Implemented runtime security and reliability work, including request-scoped authorization contexts, cross-origin checks, two-layer concurrency control, and optional telemetry. ADR-022 records the implementation as ready for independent review. |
| P0c | Planned Application Graph Compiler and structured diagnostics, building on the static extraction prototype to check canonical route declarations. |
| Subsequent v0.1 work | Planned Contract Ratchet and independent CI gates, OpenAPI 3.1 and TypeScript SDK generation, wire parity checks, and evidence for a verified API workflow. |
| v0.1.x and v0.2 | Planned database and tenant-scoped transaction integration, data compatibility checks, and further frontend integration. |
| v0.3 and beyond | Planned deployment evidence and rolling compatibility checks. The RFC describes a stable API and compatibility policy as v1.0 goals. |

See the [RFC roadmap](rfc/goort-RFC-v1.1.md#12-開発ロードマップ) for release criteria and later milestones.
