# GOort

The Harness-Native Fullstack Framework for Go.

Build with AI. Ship with evidence.

[日本語](README.ja.md)

GOort is an early-stage Go framework for building web applications whose route contracts and changes can be checked by people and automation. The current implementation covers **v0.1-P0 (P0a–P0e)**: HTTP runtime, Application Graph Compiler (AGC), Contract Snapshots & Semantic Diff, Policy Ratchet, and Outer Harness Gate. Code generation (OpenAPI / TypeScript SDK, P1a+) and database integrations are planned work.

- **AI-Native.** Typed declarations give developers and agents a common source of truth. The design calls for structured feedback and independent verification of changes.
- **SRE-by-Design.** Runtime profiles apply request deadlines, size limits, and concurrency bounds. Verification commands and recorded results are part of the project.
- **Go-Native.** The core uses `net/http` and `encoding/json/v2`, has zero third-party Go module dependencies, and exposes a standard `http.Handler`.

## Run a local example

Use Go **1.27.4 or newer**. GOort's public Go module and import path is `github.com/ShumaKitayama/goort`. These steps use a local checkout so you can run the example against its exact revision.

```sh
git clone https://github.com/ShumaKitayama/goort.git
cd goort
example_dir=$(mktemp -d)
cat > "$example_dir/go.mod" <<EOF_MODULE
module example.com/goort-health

go 1.27.4

require github.com/ShumaKitayama/goort v0.0.0

replace github.com/ShumaKitayama/goort => "$(pwd -P)"
EOF_MODULE
cd "$example_dir"
```

Save the following as `main.go` in the example directory.

```go
package main

import (
	"context"
	"log"
	"net/http"

	"github.com/ShumaKitayama/goort"
)

type healthResponse struct {
	Status string `json:"status"`
}

func main() {
	app, err := goort.New(goort.Options{},
		goort.PublicGet(goort.PublicSpec{ID: "health.get", Path: "/health"},
			func(_ context.Context, _ goort.NoInput) (healthResponse, error) {
				return healthResponse{Status: "ok"}, nil
			}),
	)
	if err != nil {
		log.Fatal(err)
	}
	log.Fatal(http.ListenAndServe("127.0.0.1:8080", app))
}
```

Run `GOWORK=off go run .`. In another terminal, `curl -fsS http://127.0.0.1:8080/health` returns `{"status":"ok"}`.

## Available in v0.1-P0 (P0a–P0e)

- **Typed routes.** `Public*`, `Auth*`, and `Tenant*` builders cover GET, POST, PUT, PATCH, and DELETE. `goort.New` validates the declarations and builds binding plans. Protected routes use application-provided authentication and authorization hooks.
- **HTTP contracts.** Go input structs separate `Path`, `Query`, `Headers`, and `Body`. JSON bodies receive strict validation. Declared route errors use RFC 9457 Problem Details. The `tools` module contains schema parity tests that compare static extraction with the runtime schema.
- **Runtime boundaries.** Request-scoped authorization contexts, cross-origin request checks using `http.CrossOriginProtection`, and `Sensitive[string]` for reducing accidental exposure at supported output boundaries. See the [security policy](SECURITY.md) for scope and reporting.
- **Reliability controls.** App-wide and profile-level concurrency limits, deadlines, and request and response size limits. Cancellation is cooperative.
- **Optional telemetry.** `goort.Observer` is the core observation interface. [`adapters/otel`](adapters/otel) is a separate module that connects it to OpenTelemetry tracing and metrics.
- **Static analysis & Contract Ratchet (`tools/`).** Fresh and incremental AGC (`goort check`, `goort graph`, `goort impact`), operation-scoped Contract Snapshots & Semantic Diff (`goort snapshot`, `goort diff`), Policy Evaluation (`goort policy`), and Outer Harness Gate (`goort gate`) with isolated candidate analysis and signed verification evidence.

## Architecture and roadmap

The [RFC](docs/rfc/goort-RFC-v1.1.md) describes how GOort aims to use Go declarations as the source for an application graph, contract checks, and generated artifacts. The [architecture and roadmap](docs/architecture.md) maps those plans to the current implementation. OpenAPI / TypeScript SDK generation (P1a+) and database integrations are planned work.

## Verify and contribute

From the repository root, run `./scripts/verify_p1a0.sh`. It checks `gofmt`, zero external dependencies in root `go.mod`, builds/vets/tests the root, `adapters/otel`, and `tools` modules independently, runs race detection and fuzz targets, and enforces fail-closed selected test verification. See [CONTRIBUTING.md](CONTRIBUTING.md) for focused checks and [ADR-032](docs/adr/ADR-032-p1a0-contract-projection-preflight.md) for the latest verification record.

## Distribution and CI status

The Go module path follows the GitHub repository as of the MIT-licensed revision. When updating from an earlier checkout, update the module requirement and imports together. The historical baseline tags retain the module path used when they were recorded.

To use the current development version of the core module in an existing Go project, run `go get github.com/ShumaKitayama/goort@main`.

The [reference GitHub Actions run](https://github.com/ShumaKitayama/goort/actions/runs/47593522122) demonstrated Trust Tier 0. See the [GitHub enforcement guide](docs/trust/github-setup.md) for the prerequisites for Trust Tier 1.

## Developer CLI (`v0.1-P0c-3`)

Build the static analysis CLI and `go vet` tool locally from `tools/`:

```sh
mkdir -p bin
(
  cd tools
  GOWORK=off go build -o ../bin/goort ./cmd/goort
  GOWORK=off go build -o ../bin/goort-vet ./cmd/goort-vet
)
./bin/goort check --format=json
./bin/goort graph --projection=contract --format=json
```

See [CLI Reference](docs/cli/reference.md), [JSON Protocol](docs/cli/protocol.md), and [AI Workflow](docs/cli/ai-workflow.md).

## License

GOort is licensed under the [MIT License](LICENSE).
