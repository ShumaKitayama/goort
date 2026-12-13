# GOort

The Harness-Native Fullstack Framework for Go.

Build with AI. Ship with evidence.

[日本語](README.ja.md)

GOort builds HTTP APIs from typed Go routes and uses those declarations to generate OpenAPI and TypeScript clients, review contract changes, and verify a checkout. The current development milestone on `main` is **v0.1-P1b-2a**, with a working Go and React example. The core is a standard `http.Handler` and has zero third-party Go module dependencies.

## Start here

| Goal | Where to start |
| --- | --- |
| Run a minimal Go endpoint | [Local Go example](#run-a-local-example) |
| Try an API through a React UI | [Fullstack task app](examples/fullstack/README.md) |
| Generate and typecheck a client | [TypeScript SDK example](examples/sdk-client/README.md) |
| Inspect a contract or verify a change | [CLI reference](docs/cli/reference.md) and [contribution guide](CONTRIBUTING.md) |
| Understand the runtime, artifacts, and CI | [Architecture and roadmap](docs/architecture.md) |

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

## What you can use today

- **Typed HTTP routes.** `Public*`, `Auth*`, and `Tenant*` builders use separate path, query, header, and body inputs. The runtime includes strict JSON binding, RFC 9457 Problem Details, deadlines, size limits, and concurrency limits. Protected routes use the application's authentication and authorization hooks. OpenTelemetry is available through a [separate adapter](adapters/otel).
- **Contract analysis.** The Application Graph Compiler (AGC) reads Go declarations. Use `check`, `graph`, or `impact` to inspect a change, and `snapshot` and `diff` to compare operation contracts. The Contract Ratchet evaluates those changes against policy.
- **OpenAPI and TypeScript.** `goort gen openapi` projects OpenAPI 3.1.1 from the graph. `goort diff openapi` checks wire compatibility. `goort gen sdk` emits a Fetch client with Valibot runtime validation.
- **Verification.** `goort verify --fast` gives incremental feedback. `--full` adds a fresh analysis, snapshot checks, Go build/vet/test, and the configured checks. Both are local Trust Tier 0. The separate `goort gate` workflow has its own [trust and GitHub setup](docs/trust/github-setup.md).
- **Fullstack example.** The [task app](examples/fullstack/README.md) runs a standalone Go API behind a same-origin Vite proxy, with separate Bearer and Cookie contract profiles. It uses synthetic credentials and in-memory data.

The [architecture and roadmap](docs/architecture.md) explains what ships in the checkout and which RFC milestones are still planned.

## Install and develop

The module and import path is `github.com/ShumaKitayama/goort`. Build the CLI from the checkout as shown in the [CLI reference](docs/cli/reference.md). For the example and SDK workflows, use the [pinned Node and npm versions](examples/fullstack/README.md#prerequisites). The [contribution guide](CONTRIBUTING.md#verify-your-change) explains which checks to run for a given change.

See the [security policy](SECURITY.md) for private reporting and the scope of the runtime and verification controls.

## License

GOort is licensed under the [MIT License](LICENSE).
