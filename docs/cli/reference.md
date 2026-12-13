# GOort CLI reference

## 1. Local Development Build

From the repository root:

```sh
mkdir -p bin
(
  cd tools
  GOWORK=off go build -o ../bin/goort ./cmd/goort
  GOWORK=off go build -o ../bin/goort-vet ./cmd/goort-vet
)
```

> [!NOTE]
> `tools/go.mod` uses a local `replace github.com/ShumaKitayama/goort => ..` directive. Do not assume `go install ...@latest` works against unpublished modules, and do not commit `bin/` binaries.

## 2. Commands

| Command | Purpose |
|---|---|
| `goort check [flags] [packages]` | Run static checks; pass `--ratchet --base=<dir>` for 3-way Contract Ratchet & 4-axis policy evaluation |
| `goort graph [flags] [packages]` | Retrieve Canonical Application Graph (`all`, `contract`, `structure`, `evidence`, or single `--operation`) |
| `goort impact --target=<kind>:<id> [flags]` | Compute static impact for `operation:<id>`, `package:<pkg>`, or `type:<pkg.Type>` |
| `goort explain <ruleId> \| --all` | Explain a canonical AGC, Ratchet, or Agent Doc rule from the Rule Catalog |
| `goort snapshot [--check \| --write]` | Verify committed snapshots against Fresh AGC (`--check`, default) or write canonical snapshots (`--write`) |
| `goort diff --base=<dir> [--candidate=<dir>]` | Compare two contract snapshot directories semantically (pass `--policy=builtin\|<path>` for 4-axis evaluation) |
| `goort gen openapi --out=<file>` | Generate OpenAPI 3.1.1 from fresh analysis; add `--check` to detect drift without writing the output |
| `goort diff openapi --base-dir=<dir> --dir=<dir>` | Compare wire compatibility with a baseline, using a pinned `oasdiff` binary and its expected SHA-256 |
| `goort gen sdk --out=<dir>` | Generate the TypeScript Fetch SDK with Valibot schemas; add `--check` to detect drift |
| `goort gen agents --out=<AGENTS.md>` | Generate a thin `AGENTS.md` guide (`<= 100` lines) from fresh analysis; add `--check` to detect stale links or commands |
| `goort verify --fast \| --full` | Run incremental feedback or fresh verification with configured checks |
| `goort cache status \| clear` | Inspect AGC cache size/cap or safely delete `.goort/cache/v1` |
| `goort version` | Print CLI, AGC, Protocol, Schema IR, Rule Set, Cache, Go, and commit versions |
| `goort help` | Show CLI usage and exit codes |
| `go vet -vettool=bin/goort-vet ./...` | Run package-local GOort rules via standard `go vet` |

## 3. Common flags

| Flag | Default | Description |
|---|---|---|
| `--format=text\|json` | `text` | Output format (`--json` is an alias for `--format=json`) |
| `--dir=<path>` | `.` | Workspace directory |
| `--entrypoint=<id>` | `""` | Filter by `entrypointId` |
| `--no-cache` | `false` | Disable AGC cache read/write (does not delete existing cache or disable `GOCACHE`) |
| `--tags=<tags>` | `""` | Go build tags |
| `--timeout=<duration>` | `0` | Analysis timeout (e.g. `30s`) |
| `--max-bytes=<n>` | `268435456` | AGC cache capacity limit in bytes (default 256 MiB, or `GOORT_CACHE_MAX_BYTES`) |

### Command-specific flags
- `graph`: `--projection=all|contract|structure|evidence`, `--operation=<operationId>`, `--limit=<n>`
- `impact`: `--target=operation:<id> | package:<pkgPath> | type:<pkgPath.TypeName>`
- `explain`: `--all`

## Verify a checkout

From the repository root, after building `bin/goort` above:

```sh
GOWORK=off ./bin/goort verify --fast --format=json --dir=examples/fullstack/backend
```

Fast mode runs incremental analysis and provisional contract checks. Read the stage results for details. Go build/vet/test, generation drift, strict TypeScript typechecking, and real HTTP E2E are outside Fast mode's scope.

Full mode runs fresh analysis, checks the snapshots, and runs Go build/vet/test for a trusted candidate. It adds checks configured by flags such as `--openapi`, `--sdk-dir`, `--base-dir`, and `--base-contracts`. To follow the complete Bearer example, including the pinned toolchain setup and exact stage IDs, see the [example verification command](../../examples/fullstack/README.md#4-unified-verification-goort-verify).

- `PASS` means the stage ran and passed. `NOT_APPLICABLE` is an unconfigured optional stage. `NOT_RUN` means a stage did not execute, and requiring an unconfigured or unavailable stage makes the run fail. `BLOCKED` can indicate that a stage needs isolation or another prerequisite.
- Fast and Full report Trust Tier 0. `--candidate-trust=untrusted` blocks candidate-code execution stages without verified OS isolation. Full mode for a trusted checkout can run its Go code, so reserve it for code you trust to execute. [Verification scope](../evidence/p1b1/limitations.md)
- `--format=json` includes the report in `data`, with `stageResults`, `overallStatus`, and `trustTier`. Check the stage IDs and statuses relevant to your change.

## Exit codes and static scope

| Exit Code | Meaning |
|---:|---|
| `0` | Completed with no `ERROR` diagnostics or mandatory `UNKNOWN` items |
| `1` | Static violation (`ERROR`), mandatory `UNKNOWN`, or missing/ambiguous target/rule |
| `2` | Invalid arguments/flags, Go syntax/load/type error, or timeout |
| `130` | Interrupted via `SIGINT`/`SIGTERM` |

`Exit 0` verifies only the supported static scope (`runtimeRegistryParity` remains `NOT_RUN`, `businessAuthorization` remains `UNKNOWN`). Target `main()` / `init()` / handlers are never executed.

## Independent CI gate
Runs the Independent Outer Harness Gate verification against a Candidate workspace using a trusted `ProtectedContext`, Approved Baseline, and Protected Policy:

```sh
goort gate \
  --base-contracts=/trusted/contracts \
  --policy=/trusted/policy.json \
  --candidate-dir=/workspace/candidate \
  --context=/trusted/context.json \
  [--reviews=/local/reviews.json] \
  [--evidence=/trusted/evidence.json] \
  [--github-api=https://api.github.com] \
  [--format=text|json]
```

- Self-attested flags (`--trusted`, `--tier`, `--approved`, `--skip-required-verification`, `--parity-result`) are strictly rejected with Exit `2`.
- Local runs (`local_simulation` / `--reviews`) always report `trustTier: 0` and `enforcementLevel: "LOCAL_SIMULATION"`.
- Exit `0`: Gate `PASS`; Exit `1`: `INVALID`, `REJECTED`, unsatisfied approval, or failed/`NOT_RUN` required check; Exit `2`: argument/environment/API/I/O error; Exit `130`: cancelled.
