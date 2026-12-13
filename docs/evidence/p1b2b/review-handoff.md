# P1b-2b independent review handoff

- Issue [#23](https://github.com/ShumaKitayama/goort/issues/23)
- Baseline commit `726e69f8857ef2ab2c8e584fefdfcae12c5e7b94`, tree `932b6689047a9e11f64f2017dc79d747d235a428`
- Implementation commit `585c6af2a1648a25937b3d423ef84815e2b256f2`, tree `eb60dce9d54fb2bc4de46a1ef8e40356bb5504f0`
- [ADR-039](../../adr/ADR-039-p1b2b-agent-interface-and-repair-workflow.md)
- [Test matrix](test-matrix.json), [evidence manifest](evidence-manifest.json), [limitations](limitations.md)

## Reproduction

Check out the implementation commit in a disposable clone. Provision `oasdiff` v1.42.0 (`GOORT_OASDIFF_BIN`, `GOORT_OASDIFF_SHA256`) and the pinned `tools/sdkgen` toolchain (`GOORT_SDKGEN_DIR`) outside the repository tree, then run:

```bash
# Implementation checkout, repository root
export PATH="$(go env GOROOT)/bin:${PATH}"
./scripts/verify_p1b2b.sh

# Baseline checkout (726e69f), repository root
./scripts/verify_p1b1.sh
```

The `AGENT-01` suite runs the generated commands verbatim with two build tags and a package filter that includes two entrypoints. It also checks that changing the impact command to name the wrong entrypoint produces `GOORT-AGENT-004`.

The [separate repair session](agent05-repair-session.log) ran on `585c6af`. To repeat `AGENT-05`:

1. Copy `examples/fullstack` and `docs/cli/ai-workflow.md` to a disposable directory with `backend/go.mod` pointing to the local repository root.
2. Remove `Permission: "tasks:write",` from `tasks.create` in `backend/internal/tasks/routes.go`.
3. Follow `examples/fullstack/AGENTS.md` and `docs/cli/ai-workflow.md` using `goort check --format=json`, `goort verify --fast --format=json`, and `goort explain GOORT-AUTH-001 --format=json`, restore the permission, and re-run `check`, `verify --fast`, `gen agents --check`, and `go test -race ./...`.

## Review and acceptance

Independently reproduce `AGENT-01` through `AGENT-05`, verify `examples/fullstack/AGENTS.md` is 100 lines or fewer, and confirm that stale links/commands fail with actionable locations while approval stays with the reviewer and project owner.
