# Security policy

## Report a vulnerability

Check the [repository Security tab](https://github.com/ShumaKitayama/goort/security). If GitHub offers **Report a vulnerability**, use it to send a private report. If the option is unavailable, open a [contact-only issue](https://github.com/ShumaKitayama/goort/issues/new?title=Request%20for%20a%20private%20security%20contact) asking a maintainer how to reach them privately. Keep vulnerability details, reproductions, credentials, and affected third-party data out of public issues and pull requests.

Once a private channel is available, include the affected commit or tag, module, Go version, relevant configuration, expected and observed behavior, and impact. Use synthetic data and redact credentials from any supporting logs.

## Runtime and tooling scope

GOort is in early development. Include the commit in reports so maintainers can identify the affected code. There is no published supported-release or response-time policy.

- `Sensitive[string]` reduces accidental disclosure through supported standard formatting, logging, marshaling, and framework response paths. Its scope excludes memory inspection, process compromise, custom reflection, and data copied into ordinary strings.
- Protected routes rely on the application’s `Authenticator` and `Authorizer` implementations. Cross-origin checks depend on browser request metadata and correct host handling by upstream proxies.
- Deadlines rely on handlers observing context cancellation. A handler that keeps running retains its concurrency permits until it exits.
- The optional OpenTelemetry adapter uses selected route and outcome metadata. Review the telemetry pipeline and application-provided observers independently.

See [ADR-022](docs/adr/ADR-022-p0b-security-and-reliability.md) for the tested boundaries, environment, and remaining risks.


Local `goort verify` runs at Trust Tier 0. Full mode can execute code from a trusted checkout. `--candidate-trust=untrusted` blocks code-executing stages when verified isolation is unavailable. Independent enforcement depends on the repository's protected configuration. See the [verification scope](docs/evidence/p1b1/limitations.md) and [GitHub setup](docs/trust/github-setup.md).

The [fullstack example](examples/fullstack/README.md) uses synthetic credentials, an in-memory store, and a cookie configured for loopback HTTP. Its browser verification covers the listed Chrome configuration. [Example verification scope](docs/evidence/p1b2a/limitations.md)
