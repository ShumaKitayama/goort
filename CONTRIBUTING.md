# Contributing to GOort

Start with the [README](README.md) for the current scope. Discuss changes to route contracts, trust boundaries, or verification criteria in an issue before implementing them. For a substantial design change, identify the relevant [RFC](docs/rfc/goort-RFC-v1.1.md) or ADR and explain the expected impact.

## Set up a checkout

Use Git, Bash, and Go 1.27.4 or newer. The race detector requires a supported platform with cgo and a C compiler. Some HTTP tests need loopback networking. The root runtime has no third-party Go module dependencies. The `tools` and `adapters/otel` modules need their dependencies in the Go module cache or access to download them.

```sh
git clone https://github.com/ShumaKitayama/goort.git
cd goort
git switch -c topic/my-change
```

The checked-in `go.work` groups the three modules for local development. Their own `go.mod` files are used by the independent checks below.

## Verify your change

The existing P0b verification entry point runs module builds and vet, uncached race tests, short fuzz runs, and repeated benchmarks. Run it from the repository root for full P0b verification.

```sh
./scripts/verify_p0b.sh
```

For focused checks, run these from the repository root. Each subshell uses its own module without the workspace.

```sh
GOWORK=off go list -m all
GOWORK=off go build ./...
GOWORK=off go vet ./...
GOWORK=off go test -race -count=1 ./...
(cd tools && GOWORK=off go test -race -count=1 ./...)
(cd adapters/otel && GOWORK=off go test -race -count=1 ./...)
```

The module list should contain only `github.com/ShumaKitayama/goort`. The tools tests cover schema parity, and the adapter tests cover tracing and metrics. See [ADR-022](docs/adr/ADR-022-p0b-security-and-reliability.md) for the P0b acceptance matrix and benchmark conditions. For documentation changes, check links and run any examples you change.

## Open a pull request

- Keep the change focused. Include the affected operation IDs, wire formats, authorization rules, or SRE defaults when relevant.
- Report the commands and results you actually observed, including checks that were skipped or blocked. For benchmark changes, include the commit, Go version, platform, configuration, and iteration count.
- Remove secrets, personal data, private URLs, and machine-specific paths from snippets, logs, and screenshots. Follow the [security policy](SECURITY.md) for suspected vulnerabilities.
