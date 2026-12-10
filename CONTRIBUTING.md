# Contributing to GOort

For changes to route contracts, authorization boundaries, or verification criteria, open an issue first. Link the relevant [RFC](docs/rfc/goort-RFC-v1.1.md) or ADR and describe the effect on consumers.

## Set up a checkout

Use Git, Bash, and Go 1.27.4 or newer. Some tests need loopback networking. Race tests require a supported platform, cgo, and a C compiler.

```sh
git clone https://github.com/ShumaKitayama/goort.git
cd goort
git switch -c topic/my-change
```

The checked-in `go.work` groups the root, `tools`, and `adapters/otel`. The commands below test their module boundaries with `GOWORK=off`. For SDK and frontend work, follow the [example's toolchain setup](examples/fullstack/README.md#2-build-goort-cli-and-regenerate--check-contracts) from a clean checkout. Its separate generator install supplies the pinned tooling for generation and TypeScript verification.

## Verify your change

| If you change | Run from the repository root |
| --- | --- |
| Runtime | `GOWORK=off go test -race -count=1 ./...` |
| Static analysis or CLI | `(cd tools && GOWORK=off go test -race -count=1 ./...)`. Tests involving the SDK generator and oasdiff need their provisioned toolchains. |
| OpenTelemetry | `(cd adapters/otel && GOWORK=off go test -race -count=1 ./...)` |
| Example routes, contracts, or frontend | Follow the [fullstack example](examples/fullstack/README.md) for standalone Go checks, generation and drift checks, frontend build, and browser verification. |
| Documentation | Check the changed links and run any commands or examples you change. |

Use `GOWORK=off go list -m all` at the root to check the runtime dependency boundary. The module list should contain only `github.com/ShumaKitayama/goort`.

Use `goort verify --fast` during editing and inspect the stage results in `--format=json` when attaching machine-readable evidence. Run configured `--full` before submitting contract changes. Use `--require-stage` for checks your change depends on and inspect the reported status for each stage. [CLI reference](docs/cli/reference.md#verify-a-checkout)

The [P1b-1 suite](scripts/verify_p1b1.sh) covers the unified verifier and earlier regression suites. The [P1b-2a suite](scripts/verify_p1b2a.sh) adds the standalone HTTP example, frontend build, contract and SDK checks, and Chrome E2E. Follow the [example setup](examples/fullstack/README.md#4-unified-verification-goort-verify) and use a disposable checkout for the full example suite. It replaces local frontend build artifacts and writes evidence files by default.

## Open a pull request

- Include affected operation IDs and changes to wire formats, authorization rules, or reliability defaults when relevant. Review snapshots and generated diffs when the source contract changes.
- List the commands and results you observed, including checks that failed or did not run. For benchmark changes, include the commit, Go version, platform, configuration, and iteration count.
- Remove secrets, personal data, private URLs, machine-specific paths, and credentials from evidence. For suspected vulnerabilities, follow the [security policy](SECURITY.md).
- The current [Contract Gate workflow](.github/workflows/goort-gate.yml) fails closed for fork pull requests. Mention the fork and your local verification results so maintainers can coordinate review.
