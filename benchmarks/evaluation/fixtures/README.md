# Evaluation Starter Fixtures (P1b-3a / RFC §13.2)

This directory contains the starter fixture templates and builder (`build.sh`) for the three evaluation arms:

- **Arm A (`A`)**: Huma v2.41.0 (`humago`) + ordinary quality gates (`go build`, `go vet`, `go test -race`, `npm ci --ignore-scripts`, `tsc --noEmit`, `vite build`).
- **Arm B (`B`)**: Identical Huma v2.41.0 (`humago`) starter code + manual AI harness (`harness/contract-harness.mjs`, `AGENTS.md`, `docs/repair-guide.md`) checking OpenAPI drift, TypeScript SDK drift, and compatibility invariants.
- **Arm C (`C`)**: Real GOort routes (`github.com/ShumaKitayama/goort` pinned via git archive `41f786170cfce0aa247a6c4df707449dd8d52cba` into `backend/_goort`), committed `.goort/contracts` snapshots, OpenAPI 3.1.1 projection, typed GOort Valibot SDK, and the functional `goort` CLI binary (`bin/goort`).

## Usage

```bash
./benchmarks/evaluation/fixtures/build.sh <A|B|C> <ABSOLUTE_EMPTY_DEST>
```

The builder copies only allowlisted public files into `DEST`, rejects non-absolute or non-empty destinations, creates no `.git` directories or symlinks, and strips private/oracle material.

Every generated starter root includes `./public.sh` to run the arm's verification gates.
