# ADR-038 Fullstack developer example

- Ready for Independent Review. Owner acceptance pending.
- Issue [#22](https://github.com/ShumaKitayama/goort/issues/22)
- [P1b-2a specification](../rfc/v0.1-p1b2a-fullstack-developer-example-spec.md)

## Context

A developer needs a working example from a typed GOort route to a generated
TypeScript client. RFC v1.1 §8.5 reserves the dedicated development
orchestrator for a later release.

## Decision

Use an isolated Go example module and a React 19 / TypeScript 6 / Vite 6
frontend under [examples/fullstack](../../examples/fullstack/README.md).
The example runs the Go API independently and links to the repository
through an example-local Go module replacement until distribution is available.

The API exposes public health, authenticated identity, and tenant-scoped
task list and creation. Two explicit authentication profiles use the same
domain and separate generated contracts. The fixture grants permissions
by tenant and stores tasks in memory. It preserves int64 IDs as JSON strings.

The Vite development server forwards /api requests to the Go server with
the original Host, Origin, and request target. Both bind to loopback by
default. Cookie mode uses a host-only HttpOnly, SameSite=Lax fixture cookie.
Bearer mode accepts its credential at runtime. The frontend uses the
generated SDK for API calls and handles fixture session setup separately.

Commit the snapshots, OpenAPI projections, and both SDKs with their
manifests. The verification script checks the standalone API without Node,
both browser profiles, and drift using the existing GOort CLI. The configured
Full run requires Go build/vet/test, snapshot check, OpenAPI and SDK drift,
and TypeScript typecheck. Browser coverage is a separate stage of the suite.

## Consequences

A fresh checkout uses the locked generator from a separate tool directory.
Changes to the Go contract flow through explicit regeneration and read-only
checks. Local verification runs at Trust Tier 0. See the
[review handoff](../evidence/p1b2a/review-handoff.md) for the verified
commits and [limitations](../evidence/p1b2a/limitations.md) for scope.
