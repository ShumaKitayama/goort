# Architecture and roadmap

## From a Go route to a checked change

Applications declare typed routes and call `goort.New`. The runtime validates the declarations, compiles schema and binding plans, and registers handlers on `http.ServeMux`. The Application Graph Compiler (AGC) reads supported Go declarations statically. The runtime serves HTTP as an `http.Handler`, and the tools module uses the graph for analysis and generation.

```mermaid
flowchart LR
    GO[Typed Go declarations] --> RUN[net/http runtime]
    GO --> AGC[Application Graph Compiler]
    AGC --> SNAP[Operation snapshots]
    AGC --> OA[OpenAPI 3.1.1]
    OA --> SDK[TypeScript SDK and Valibot validators]
    SNAP --> DIFF[Semantic diff and policy]
    OA --> COMPAT[OpenAPI compatibility]
    DIFF --> VERIFY[Configured verification]
    COMPAT --> VERIFY
```

The [RFC](rfc/goort-RFC-v1.1.md) describes three design principles. Typed declarations and runtime boundaries constrain what an operation accepts and does. Graph views, diagnostics, and contract diffs give feedback about a change. An independently controlled CI harness can evaluate changes against protected policy and evidence under the configured trust model. Local `goort verify` results stay at Trust Tier 0.

## Repository layout

| Path | Responsibility |
| --- | --- |
| [Root module](../go.mod) | Typed HTTP runtime. It owns input binding, authorization hooks, error mapping, and reliability controls. |
| [`tools`](../tools/go.mod) | Static analysis, snapshots, contract checks, generation, and verification. The CLI and `goort-vet` are built from this module. |
| [`adapters/otel`](../adapters/otel/go.mod) | Optional OpenTelemetry adapter for the runtime `Observer`. |
| [`examples/fullstack`](../examples/fullstack/README.md) | Go API, React UI, committed OpenAPI and SDK artifacts for Bearer and Cookie, and separate browser E2E tests. |

## Design decisions and scope

| Area | Available in the checkout | Design and evidence |
| --- | --- | --- |
| P0 runtime | Typed routes, separate input sources, strict JSON, scoped authorization, cross-origin checks, and limits. | [ADR-020](adr/ADR-020-http-foundation.md), [ADR-021](adr/ADR-021-p0a-schema-and-binder.md), [ADR-022](adr/ADR-022-p0b-security-and-reliability.md) |
| P0 analysis and trust | Fresh and incremental AGC, operation snapshots, semantic diff, Contract Ratchet, and the Outer Harness gate. | [CLI reference](cli/reference.md), [Ratchet](contracts/ratchet.md), [trust model](trust/threat-model.md) |
| P1a projection and SDK | OpenAPI 3.1.1 projection, OpenAPI compatibility checks, a Fetch SDK, and Valibot schemas for client validation. | [ADR-033](adr/ADR-033-p1a1-openapi-projection.md), [ADR-034](adr/ADR-034-p1a2-openapi-compatibility.md), [ADR-036](adr/ADR-036-p1a4-runtime-validated-sdk.md) |
| P1b-1 verification | `goort verify --fast` and `--full` with stage-level results, including explicit skipped or unconfigured stages. | [ADR-037](adr/ADR-037-p1b1-unified-verification-harness.md), [verification limits](evidence/p1b1/limitations.md) |
| P1b-2a example | A standalone task API and same-origin React example, with generation, drift, and Chrome checks. | [ADR-038](adr/ADR-038-p1b2a-fullstack-developer-example.md), [example verification scope](evidence/p1b2a/limitations.md) |

## Planned work

The [RFC roadmap](rfc/goort-RFC-v1.1.md#12-開発ロードマップ) describes release criteria and later milestones. Database adapters and tenant-scoped transactions, further frontend integration, expanded deployment evidence, and a stable v1 API remain roadmap items. The example's synthetic credentials and in-memory store define its local demonstration scope.
