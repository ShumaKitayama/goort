# P1b-2a independent review handoff

- Issue [#22](https://github.com/ShumaKitayama/goort/issues/22)
- Baseline commit `d6c9a5d429866dd8b92db27f78a880f06da7a4b8`, tree `bf2fbb54dc33ad807c34b4ac9ec78c8062064267`
- Implementation commit `cf5bf69864e0c5bbd538b4b8d7c0ed831ea917ce`, tree `2a2cb94101f870ba982fad8dcc4c5387eef55a3c`
- [ADR-038](../../adr/ADR-038-p1b2a-fullstack-developer-example.md)
- [Test matrix](test-matrix.json), [evidence manifest](evidence-manifest.json), [limitations](limitations.md)

## Reproduction

Check out the implementation commit in a disposable clone. Follow the
[example README](../../../examples/fullstack/README.md) to provision the
SDK generator outside the source tree and to generate, check, and build
both frontend SDK profiles. Use Chrome 158.0.8127.109 and, if needed, set
`GOORT_CHROME_BIN` to its executable.

Supply oasdiff v1.42.0 and the independently verified binary SHA-256.
Run the following commands from the stated directories and compare the
recorded exit codes and required stage statuses.

```bash
# Implementation checkout, repository root
./scripts/verify_p1b2a.sh

# Baseline checkout, repository root
./scripts/verify_p1b1.sh

# Each checkout, repository root, sequentially on one machine
export GOWORK=off
export PATH="$(go env GOROOT)/bin:$PATH"
go test -mod=readonly -run='^$' -bench='^Benchmark(Health|CreateOrder)$' -benchmem -count=5 .
(cd tools && GOORT_RUN_PERF=1 go test -mod=readonly -count=1 -v -run '^TestP1b1_Perf_FastAndFull$' ./internal/verify)
```

The browser report contains the SDK-visible outcomes and the HTTP results
captured through Chrome and the proxy. The drift report lists each generator
command, exit code, the per-file SHA-256 values, and Fast/Full stage status.
The matrix links parent DEV-01 through DEV-05 to the detailed checks.

## Review and acceptance

Independently reproduce clean onboarding, Bearer and Cookie browser flows,
the Host and CSRF checks, and Fresh generation plus drift. Record any
unexecuted requirement as NOT_RUN or BLOCKED. The project owner records
acceptance after the independent review.
